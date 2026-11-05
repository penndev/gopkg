// Command geolite2 将 MaxMind GeoLite2 City 与 ASN MMDB 转为 ipregion.geolite.db。
//
//	go run ./ipregion/maker/geolite2
//
// 环境变量：MAXMIND_ID、MAXMIND_KEY、CITY_FILE、ASN_FILE、WORK_DIR、OUT_DB、VERSION、REMARK。
package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/oschwald/maxminddb-golang"
	"github.com/penndev/gopkg/ipregion/db"
	"github.com/penndev/gopkg/ipregion/maker"
)

type cityRecord struct {
	Country struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"registered_country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}

type asnRecord struct {
	Organization string `maxminddb:"autonomous_system_organization"`
}

type textRow struct {
	Start netip.Addr
	Areas []string
	ISP   string
}

type boundary struct {
	areaEnd   bool
	areaStart bool
	area      []string
	ispEnd    bool
	ispStart  bool
	isp       string
}

// Options 是 GeoLite2 制库参数，便于本地 CLI 与 GitHub Actions 使用同一构建入口。
type Options struct {
	WorkDir    string
	CityFile   string
	ASNFile    string
	AccountID  string
	LicenseKey string
	Version    string
	Remark     string
	OutDB      string
}

func main() {
	opt := Options{
		WorkDir:    envOr("WORK_DIR", filepath.Join("build", "geolite2")),
		CityFile:   envOr("CITY_FILE", "GeoLite2-City.mmdb"),
		ASNFile:    envOr("ASN_FILE", "GeoLite2-ASN.mmdb"),
		AccountID:  os.Getenv("MAXMIND_ID"),
		LicenseKey: os.Getenv("MAXMIND_KEY"),
		Version:    envOr("VERSION", db.DefaultVersion),
		Remark:     os.Getenv("REMARK"),
		OutDB:      os.Getenv("OUT_DB"),
	}
	if err := Build(opt); err != nil {
		log.Fatal(err)
	}
}

// Build 从本地 MMDB 准备 geolist，复用 maker 公共逻辑生成 GeoLite2 数据库。
func Build(opt Options) error {
	if opt.WorkDir == "" {
		return fmt.Errorf("WorkDir 不能为空")
	}
	if err := os.MkdirAll(opt.WorkDir, 0o755); err != nil {
		return err
	}
	if err := ensureMMDB(opt.WorkDir, opt.CityFile, "GeoLite2-City", opt.AccountID, opt.LicenseKey); err != nil {
		return fmt.Errorf("GeoLite2 City: %w", err)
	}
	if err := ensureMMDB(opt.WorkDir, opt.ASNFile, "GeoLite2-ASN", opt.AccountID, opt.LicenseKey); err != nil {
		return fmt.Errorf("GeoLite2 ASN: %w", err)
	}
	cityPath := resolveInput(opt.WorkDir, opt.CityFile)
	asnPath := resolveInput(opt.WorkDir, opt.ASNFile)
	version := opt.Version
	if version == "" {
		version = db.DefaultVersion
	}
	outDB := opt.OutDB
	if outDB == "" {
		outDB = filepath.Join(opt.WorkDir, "ipregion.geolite.db")
	}
	remark := opt.Remark
	if remark == "" {
		remark = "GeoLite2 City+ASN. This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com."
	}

	cityEvents, err := readCityEvents(cityPath)
	if err != nil {
		return err
	}
	asnEvents, err := readASNEvents(asnPath)
	if err != nil {
		return err
	}
	mergeEvents(cityEvents, asnEvents)

	for _, family := range []struct {
		ipv4 bool
		name string
	}{
		{ipv4: true, name: maker.GeoListV4},
		{ipv4: false, name: maker.GeoListV6},
	} {
		rows := sweepEvents(cityEvents, family.ipv4)
		path := filepath.Join(opt.WorkDir, family.name)
		if err := writeGeoList(path, rows); err != nil {
			return err
		}
		log.Printf("已导出 geolist: %s (%d intervals)", path, len(rows))
	}
	if err := maker.ExportFromGeoLists(opt.WorkDir); err != nil {
		return err
	}
	if err := maker.BuildDBFromDir(opt.WorkDir, outDB, version, remark); err != nil {
		return err
	}
	log.Printf("已写出: %s", outDB)
	return nil
}

func readCityEvents(path string) (map[netip.Addr]*boundary, error) {
	r, err := openExpected(path, "GeoLite2-City")
	if err != nil {
		return nil, err
	}
	defer r.Close()

	events := make(map[netip.Addr]*boundary)
	networks := r.Networks()
	maxminddb.SkipAliasedNetworks(networks)
	count := 0
	for networks.Next() {
		var record cityRecord
		network, err := networks.Network(&record)
		if err != nil {
			return nil, fmt.Errorf("读取 City 网络: %w", err)
		}
		prefix, err := prefixFromNetwork(network)
		if err != nil {
			return nil, err
		}
		areas := cityAreas(record)
		if len(areas) == 0 {
			continue
		}
		if err := addAreaRange(events, prefix, areas); err != nil {
			return nil, err
		}
		count++
	}
	if err := networks.Err(); err != nil {
		return nil, fmt.Errorf("遍历 City 网络: %w", err)
	}
	if count == 0 {
		return nil, fmt.Errorf("GeoLite2 City 没有可用网络记录: %s", path)
	}
	log.Printf("已读取 City 网络: %d", count)
	return events, nil
}

func readASNEvents(path string) (map[netip.Addr]*boundary, error) {
	r, err := openExpected(path, "GeoLite2-ASN")
	if err != nil {
		return nil, err
	}
	defer r.Close()

	events := make(map[netip.Addr]*boundary)
	networks := r.Networks()
	maxminddb.SkipAliasedNetworks(networks)
	count := 0
	for networks.Next() {
		var record asnRecord
		network, err := networks.Network(&record)
		if err != nil {
			return nil, fmt.Errorf("读取 ASN 网络: %w", err)
		}
		org := strings.TrimSpace(record.Organization)
		if org == "" {
			continue
		}
		prefix, err := prefixFromNetwork(network)
		if err != nil {
			return nil, err
		}
		if err := addISPRange(events, prefix, org); err != nil {
			return nil, err
		}
		count++
	}
	if err := networks.Err(); err != nil {
		return nil, fmt.Errorf("遍历 ASN 网络: %w", err)
	}
	if count == 0 {
		return nil, fmt.Errorf("GeoLite2 ASN 没有可用网络记录: %s", path)
	}
	log.Printf("已读取 ASN 网络: %d", count)
	return events, nil
}

func openExpected(path, wantType string) (*maxminddb.Reader, error) {
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开 MMDB %s: %w", path, err)
	}
	if r.Metadata.DatabaseType != wantType {
		r.Close()
		return nil, fmt.Errorf("%s 数据类型为 %q，预期 %q", path, r.Metadata.DatabaseType, wantType)
	}
	if err := r.Verify(); err != nil {
		r.Close()
		return nil, fmt.Errorf("校验 MMDB %s: %w", path, err)
	}
	return r, nil
}

func cityAreas(record cityRecord) []string {
	country := localizedName(record.Country.Names)
	if country == "" {
		country = localizedName(record.RegisteredCountry.Names)
	}
	var areas []string
	if country != "" {
		areas = append(areas, country)
	}
	for _, subdivision := range record.Subdivisions {
		if name := localizedName(subdivision.Names); name != "" && (len(areas) == 0 || areas[len(areas)-1] != name) {
			areas = append(areas, name)
		}
	}
	if city := localizedName(record.City.Names); city != "" && (len(areas) == 0 || areas[len(areas)-1] != city) {
		areas = append(areas, city)
	}
	return areas
}

func localizedName(names map[string]string) string {
	if name := strings.TrimSpace(names["en"]); name != "" {
		return name
	}
	if name := strings.TrimSpace(names["zh-CN"]); name != "" {
		return name
	}
	return ""
}

func prefixFromNetwork(network *net.IPNet) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(network.String())
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("解析网络前缀 %q: %w", network, err)
	}
	return prefix.Masked(), nil
}

func addAreaRange(events map[netip.Addr]*boundary, prefix netip.Prefix, areas []string) error {
	start := eventAt(events, prefix.Addr())
	start.areaStart = true
	start.area = append([]string(nil), areas...)
	last, err := prefixLast(prefix)
	if err != nil {
		return err
	}
	if end := last.Next(); end.IsValid() {
		eventAt(events, end).areaEnd = true
	}
	return nil
}

func addISPRange(events map[netip.Addr]*boundary, prefix netip.Prefix, org string) error {
	start := eventAt(events, prefix.Addr())
	start.ispStart = true
	start.isp = org
	last, err := prefixLast(prefix)
	if err != nil {
		return err
	}
	if end := last.Next(); end.IsValid() {
		eventAt(events, end).ispEnd = true
	}
	return nil
}

func prefixLast(prefix netip.Prefix) (netip.Addr, error) {
	prefix = prefix.Masked()
	addr := prefix.Addr()
	bytes := append([]byte(nil), addr.AsSlice()...)
	width := len(bytes) * 8
	for bit := prefix.Bits(); bit < width; bit++ {
		bytes[bit/8] |= byte(1 << (7 - bit%8))
	}
	if addr.Is4() {
		var last [4]byte
		copy(last[:], bytes)
		return netip.AddrFrom4(last), nil
	}
	if addr.Is6() {
		var last [16]byte
		copy(last[:], bytes)
		return netip.AddrFrom16(last), nil
	}
	return netip.Addr{}, fmt.Errorf("不支持的 IP 前缀: %s", prefix)
}

func eventAt(events map[netip.Addr]*boundary, addr netip.Addr) *boundary {
	event := events[addr]
	if event == nil {
		event = &boundary{}
		events[addr] = event
	}
	return event
}

func mergeEvents(events ...map[netip.Addr]*boundary) {
	for _, source := range events[1:] {
		for addr, src := range source {
			dst := eventAt(events[0], addr)
			if src.areaEnd {
				dst.areaEnd = true
			}
			if src.areaStart {
				dst.areaStart = true
				dst.area = src.area
			}
			if src.ispEnd {
				dst.ispEnd = true
			}
			if src.ispStart {
				dst.ispStart = true
				dst.isp = src.isp
			}
		}
	}
}

func sweepEvents(events map[netip.Addr]*boundary, ipv4 bool) []textRow {
	keys := make([]netip.Addr, 0, len(events))
	for addr := range events {
		if addr.Is4() == ipv4 {
			keys = append(keys, addr)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Compare(keys[j]) < 0 })

	zero := netip.IPv6Unspecified()
	if ipv4 {
		zero = netip.IPv4Unspecified()
	}

	rows := []textRow{{Start: zero}}
	var areas []string
	isp := ""
	for _, addr := range keys {
		event := events[addr]
		if event.areaEnd {
			areas = nil
		}
		if event.ispEnd {
			isp = ""
		}
		if event.areaStart {
			areas = append(areas[:0], event.area...)
		}
		if event.ispStart {
			isp = event.isp
		}
		if addr == zero {
			rows[0].Areas = append([]string(nil), areas...)
			rows[0].ISP = isp
			continue
		}
		last := rows[len(rows)-1]
		if equalAreas(last.Areas, areas) && last.ISP == isp {
			continue
		}
		rows = append(rows, textRow{Start: addr, Areas: append([]string(nil), areas...), ISP: isp})
	}
	return rows
}

func equalAreas(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func writeGeoList(path string, rows []textRow) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	for i, row := range rows {
		end := netip.Addr{}
		if i+1 < len(rows) {
			end = previousAddress(rows[i+1].Start)
		} else {
			if row.Start.Is4() {
				end = netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xff})
			} else {
				end = netip.AddrFrom16([16]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
			}
		}
		region := strings.Join(row.Areas, ">")
		if err := w.Write([]string{row.Start.String(), end.String(), region, row.ISP}); err != nil {
			f.Close()
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func previousAddress(addr netip.Addr) netip.Addr {
	if addr.Is4() {
		b := addr.As4()
		for i := len(b) - 1; i >= 0; i-- {
			if b[i] > 0 {
				b[i]--
				break
			}
			b[i] = 0xff
		}
		return netip.AddrFrom4(b)
	}
	b := addr.As16()
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] > 0 {
			b[i]--
			break
		}
		b[i] = 0xff
	}
	return netip.AddrFrom16(b)
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func resolveInput(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}
