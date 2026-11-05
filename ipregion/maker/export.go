package maker

import (
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/penndev/gopkg/ipregion/db"
)

// ExportFromGeoLists 读取四列 CSV geolist，写出 Area/ISP 与 v4/v6 段表中间文件。
func ExportFromGeoLists(workDir string) error {
	for _, name := range []string{GeoListV4, GeoListV6} {
		if !FileReady(filepath.Join(workDir, name)) {
			return fmt.Errorf("缺少 %s，请先导出 geolist", name)
		}
	}

	d := newDict()
	for _, name := range []string{GeoListV4, GeoListV6} {
		if err := forEachGeo(filepath.Join(workDir, name), func(_, _, region, isp string) error {
			d.learnColumns(region, isp)
			return nil
		}); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	v4, err := ingestGeoList(filepath.Join(workDir, GeoListV4), d, db.NewSegmentV4)
	if err != nil {
		return fmt.Errorf("%s: %w", GeoListV4, err)
	}
	v6, err := ingestGeoList(filepath.Join(workDir, GeoListV6), d, db.NewSegmentV6)
	if err != nil {
		return fmt.Errorf("%s: %w", GeoListV6, err)
	}

	areaPath := filepath.Join(workDir, FileArea)
	if err := WriteJSON(areaPath, d.areas, true); err != nil {
		return err
	}
	log.Printf("已写出: %s (%d areas)", areaPath, len(d.areas))

	ispPath := filepath.Join(workDir, FileISP)
	if err := WriteJSON(ispPath, d.isps, true); err != nil {
		return err
	}
	log.Printf("已写出: %s (%d isps)", ispPath, len(d.isps))

	v4Path := filepath.Join(workDir, FileV4)
	if err := WriteSegmentV4File(v4Path, v4); err != nil {
		return err
	}
	log.Printf("已写出: %s (%d segments, %d bytes/rec)", v4Path, len(v4), db.SegmentV4Size)

	v6Path := filepath.Join(workDir, FileV6)
	if err := WriteSegmentV6File(v6Path, v6); err != nil {
		return err
	}
	log.Printf("已写出: %s (%d segments, %d bytes/rec)", v6Path, len(v6), db.SegmentV6Size)
	return nil
}

func ingestGeoList[T any](
	path string,
	d *dict,
	newSeg func(ip netip.Addr, areaID, ispID uint32) (T, error),
) ([]T, error) {
	var segs []T
	err := forEachGeo(path, func(start, _, region, isp string) error {
		ip, err := netip.ParseAddr(start)
		if err != nil {
			return fmt.Errorf("start IP: %w", err)
		}
		areaID, ispID := d.resolveColumns(region, isp)
		seg, err := newSeg(ip, areaID, ispID)
		if err != nil {
			return err
		}
		segs = append(segs, seg)
		return nil
	})
	return segs, err
}

func forEachGeo(path string, fn func(start, end, region, isp string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = 4
	r.ReuseRecord = true
	lineNo := 0
	for {
		ps, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("第 %d 行 CSV 格式错误: %w", lineNo+1, err)
		}
		lineNo++
		start, end := strings.TrimSpace(ps[0]), strings.TrimSpace(ps[1])
		startIP, err := netip.ParseAddr(start)
		if err != nil {
			return fmt.Errorf("第 %d 行起始 IP 无效: %w", lineNo, err)
		}
		endIP, err := netip.ParseAddr(end)
		if err != nil {
			return fmt.Errorf("第 %d 行结束 IP 无效: %w", lineNo, err)
		}
		if startIP.Is4() != endIP.Is4() || startIP.Compare(endIP) > 0 {
			return fmt.Errorf("第 %d 行 IP 范围无效: %s - %s", lineNo, start, end)
		}
		if err := fn(start, end, ps[2], ps[3]); err != nil {
			return fmt.Errorf("第 %d 行: %w", lineNo, err)
		}
	}
}
