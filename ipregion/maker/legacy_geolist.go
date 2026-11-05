package maker

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ConvertLegacyGeoList converts the legacy CZDB start|end|region text into the
// shared start,end,region,isp CSV format.
func ConvertLegacyGeoList(inputPath, outputPath string) error {
	d := newDict()
	if err := forEachLegacyGeo(inputPath, func(_, _, value string) error {
		d.learn(value)
		return nil
	}); err != nil {
		return err
	}
	d.dropConcatChildren()

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(outputPath), ".geolist-*.csv")
	if err != nil {
		return err
	}
	tempPath := out.Name()
	defer os.Remove(tempPath)
	w := csv.NewWriter(out)
	err = forEachLegacyGeo(inputPath, func(start, end, value string) error {
		areas, isp := d.resolveLegacyPath(value)
		return w.Write([]string{start, end, strings.Join(areas, ">"), isp})
	})
	w.Flush()
	if err == nil {
		err = w.Error()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tempPath, outputPath)
}

func forEachLegacyGeo(path string, fn func(start, end, value string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, "|", 3)
		if len(fields) != 3 {
			return fmt.Errorf("第 %d 行格式错误: %s", lineNo, line)
		}
		if err := fn(strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1]), strings.TrimSpace(fields[2])); err != nil {
			return fmt.Errorf("第 %d 行: %w", lineNo, err)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return nil
}
