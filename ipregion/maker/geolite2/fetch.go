package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/penndev/gopkg/ipregion/maker"
)

const maxMindDownloadURL = "https://download.maxmind.com/geoip/databases/%s/download?suffix=tar.gz"

// ensureMMDB 仅在本地 MMDB 不存在时，从 MaxMind 下载对应数据库。
func ensureMMDB(dir, fileName, database, accountID, licenseKey string) error {
	dest := resolveInput(dir, fileName)
	if maker.FileReady(dest) {
		fmt.Printf("已存在 %s，跳过下载\n", dest)
		return nil
	}
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(licenseKey) == "" {
		return fmt.Errorf("文件不存在: %s；下载需要设置 MAXMIND_ID（Account ID）和 MAXMIND_KEY（License key）", dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	url := fmt.Sprintf(maxMindDownloadURL, database)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(accountID, licenseKey)
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("MaxMind 下载返回 HTTP %s", resp.Status)
	}

	if err := extractMMDB(resp.Body, database+".mmdb", dest); err != nil {
		return err
	}
	fmt.Printf("已下载: %s\n", dest)
	return nil
}

func extractMMDB(r io.Reader, expectedName, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("读取 MaxMind tar.gz: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("MaxMind 压缩包中未找到 %s", expectedName)
		}
		if err != nil {
			return fmt.Errorf("读取 MaxMind tar: %w", err)
		}
		if filepath.Base(header.Name) != expectedName || (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) {
			continue
		}

		out, err := os.CreateTemp(filepath.Dir(dest), ".geolite2-*.mmdb")
		if err != nil {
			return err
		}
		tempName := out.Name()
		ok := false
		defer func() {
			if !ok {
				_ = os.Remove(tempName)
			}
		}()
		if _, err := io.Copy(out, tr); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		if err := os.Rename(tempName, dest); err != nil {
			return err
		}
		ok = true
		return nil
	}
}
