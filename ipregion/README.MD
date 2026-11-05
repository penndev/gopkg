# IpRegion

`ipregion` 是一个同时支持 IPv4 和 IPv6 的 IP 地域查询库，提供 IP 到地域/运营商，以及地域/运营商到 IP 段的双向查询。数据来自 CZDB 或 MaxMind GeoLite2，分别生成 `ipregion.czdb.db` 和 `ipregion.geolite.db`。

## 使用指南

### 安装与获取数据库

```bash
go get github.com/penndev/gopkg/ipregion
```

从 [GitHub Releases](https://github.com/penndev/gopkg/releases/tag/ipregion-db) 选择数据来源并下载 `ipregion.czdb.db` 或 `ipregion.geolite.db`，或按本文“数据库构建与数据来源”部分自行生成。`ipregion.Open` 可以打开任一文件。

### 基本查询示例

```go
s, err := ipregion.Open("ipregion.geolite.db", ipregion.ModeMemory)
if err != nil {
	log.Fatal(err)
}
defer s.Close()

info, err := s.Find("8.8.8.8")
if err != nil {
	log.Fatal(err)
}
fmt.Println(info.Area.Name, info.ISP.Name)
```

### 查询 API

| 用途 | 方法 | 说明 |
|---|---|---|
| IP 查询 | `Find` / `FindAddr` | 返回地域和运营商；`FindAddr` 接受 `netip.Addr` |
| 地域查询 | `Area` | 按 ID 查询地域，返回结果包含父级链 |
| 地域树 | `Areas` | 按父级 ID 查询直接下级，返回字典节点 |
| 运营商查询 | `ISP` / `ISPs` / `SearchISPs` | 按 ID 查询、列出或按名称搜索 |
| 地域反查 | `FindRanges` | 按地域查询 IP 段，包含全部下级；地域 ID 为 0 表示全部地域 |
| 运营商反查 | `FindISPRanges` | 按运营商查询 IP 段 |
| 数据库摘要 | `Meta` | 读取版本、备注和段数等信息 |

`FindRanges` 和 `FindISPRanges` 可分别指定是否包含 IPv4、IPv6。全量反查可能返回大量结果，内存开销主要来自结果切片。`Area`、`Areas`、`ISP`、`ISPs` 和 `SearchISPs` 没有错误返回值；文件模式下临时文件读取失败时按未找到处理。

### 打开模式

`Open(path, mode)` 的两种模式查询接口和结果一致：

| 模式 | 数据存放方式 | 适用场景 |
|---|---|---|
| `ModeMemory` | 整库分段解压到内存 | 默认模式，适合追求查询速度 |
| `ModeFile` | 段表流式解压到临时文件，内存保存字典和索引 | 内存受限环境 |

两种模式都应调用 `Close`。`ModeFile` 会删除其创建的临时文件和目录。


### 示例：反查地域范围

```go
roots := s.Areas(0) // parentID=0 为顶级地域
if len(roots) > 0 {
	ranges, err := s.FindRanges(roots[0].ID, true, false) // 仅 IPv4，包含下级
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("ranges=%d\n", len(ranges))
}
```

## 数据库格式与查询原理

### 文件布局与编码

两个正式库使用相同格式：明文 Header 和四个独立 gzip 数据段组成，依次是 Area 字典、ISP 字典、IPv4 段表和 IPv6 段表。每段独立 gzip（`BestCompression`），Header 偏移指向压缩后的 `[Start, End)` 字节区间；每段解压大小不得超过 `db.MaxSectionSize`（1 GiB）。偏移和 ID 使用 `uint32`，多字节整数采用大端序。

### Header

Header 字段依次为：26 字节 Magic（`0xff` 加 `|github.com/penndev/gopkg`）、1 字节 Version 长度及版本、Area/ISP/IPv4/IPv6 四组各 4 字节起止偏移、1 字节备注长度及备注、固定 `0xff` 尾字节。Version 与 Remark 最长各 255 字节，Header 最大 571 字节。

### 字典

字典解压后为 JSON 数组。Area 含 `ID`、`ParentID`、`Name`；ISP 含 `ID`、`Name`。ID 从 1 起按数组顺序递增，0 表示无对应值；Area 父级先于子级出现。

### IP 段表与查询

段表按起始 IP 升序排列，只存每段起始地址；段终点由下一条记录的起始地址减一推导，最后一段延伸至地址族末尾。IPv4 记录固定 12 字节（4 字节 Start、4 字节 AreaID、4 字节 ISPID）；IPv6 记录固定 24 字节（16 字节 Start、4 字节 AreaID、4 字节 ISPID）。

`ipregion/db` 提供完整库的 `Encode` / `Decode`、查询索引 `Open` / `NewIndex`、按下标读取段记录的 `V4At` / `V6At` 和批量读取方法，以及 Header、压缩、段记录编解码工具。查询与制库实现分别位于 `ipregion`、`ipregion/maker`、`ipregion/maker/czdb` 和 `ipregion/maker/geolite2`。


## 数据库构建与数据来源

### 下载已构建数据库

可以从 [Releases](https://github.com/penndev/gopkg/releases/tag/ipregion-db) 下载两个来源对应的数据库，也可以在仓库根目录使用下面任一数据源构建。GitHub Actions 工作流 `.github/workflows/ipregion-db.yml` 会在 `main` 分支相关代码更新或手动运行时构建并发布 `ipregion.czdb.db` 与 `ipregion.geolite.db`。

### MaxMind GeoLite2

从 MaxMind 账户下载并解压 GeoLite2 City 与 ASN 数据库到 `build/geolite2`（即默认 `WORK_DIR`）：

```text
build/geolite2/GeoLite2-City.mmdb
build/geolite2/GeoLite2-ASN.mmdb
```

在仓库根目录执行：

```bash
go run ./ipregion/maker/geolite2
```

下载或读取 MMDB、生成文本、中间文件和默认输出都使用 `build/geolite2`，包括：

```text
build/geolite2/geolist_v4.csv / build/geolite2/geolist_v6.csv
build/geolite2/ipregion.area / build/geolite2/ipregion.isp
build/geolite2/ipregion.v4 / build/geolite2/ipregion.v6
build/geolite2/ipregion.geolite.db
```

GeoLite2 生成无表头的 CSV，每行字段依次为 `StartIP,EndIP,Region,ISP`。地域层级用 `>` 分隔，例如 `United States>California>Los Angeles`；ISP 单独占一列。地域名称优先使用英文，缺少英文名称时回退到中文。随后 CZDB 与 GeoLite2 共用 `ExportFromGeoLists`，从 CSV 生成区域字典、运营商字典和 IPv4/IPv6 段表。没有地区或 ASN 信息时相应字段为空，对应数据库中的 ID 0。

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `CITY_FILE` | `GeoLite2-City.mmdb` | City 文件名或路径 |
| `ASN_FILE` | `GeoLite2-ASN.mmdb` | ASN 文件名或路径 |
| `WORK_DIR` | `build/geolite2` | MMDB、文本、中间产物和默认输出目录 |
| `OUT_DB` | `$WORK_DIR/ipregion.geolite.db` | 正式库输出路径 |
| `VERSION` | `1.0.0` | 写入 Header 的版本 |
| `REMARK` | 内置 MaxMind 归属声明 | 写入 Header 的备注；自定义时应保留完整归属声明 |

程序先检查 `WORK_DIR` 中的 City 和 ASN MMDB 是否已存在：两个文件都存在时直接处理，不下载；仅缺失的文件会从 MaxMind 下载到 `WORK_DIR`。下载缺失文件时需要设置 `MAXMIND_ID`（Account ID）和 `MAXMIND_KEY`（License key）；已有本地 MMDB 时无需设置凭证。GitHub Actions 使用 GeoLite2 时，在仓库 Actions Secrets 中配置同名的 `MAXMIND_ID` 和 `MAXMIND_KEY`；不要将密钥提交到仓库。

使用和分发 GeoLite 数据时，须遵守 [GeoLite EULA](https://www.maxmind.com/en/geolite/eula) 和 [MaxMind 数据分发说明](https://support.maxmind.com/knowledge-base/articles/sell-or-display-data-from-geolite-databases-and-web-services)，并按其要求保留归属声明、更新和处理旧数据。

### CZDB

在仓库根目录执行：

```bash
export CZDB_KEY=...                       # 必填：解密密钥
export CZDB_FILE=https://.../czdb.zip     # 可选：下载地址；也可使用已有文件
export WORK_DIR=build/czdb
export OUT_DB=build/czdb/ipregion.czdb.db
go run ./ipregion/maker/czdb
```

| 环境变量 | 必填 | 默认值 | 说明 |
|---|---:|---|---|
| `CZDB_KEY` | 是 | — | 解密密钥 |
| `CZDB_FILE` | 否 | — | CZDB ZIP 下载地址 |
| `WORK_DIR` | 否 | `build/czdb` | CZDB、中间产物和默认输出目录 |
| `OUT_DB` | 否 | `$WORK_DIR/ipregion.czdb.db` | 正式库输出路径 |
| `VERSION` | 否 | `1.0.0` | 写入 Header 的版本 |
| `REMARK` | 否 | 空 | 写入 Header 的备注 |
| `FORCE_GEO` | 否 | 空 | 设为 `1` 或 `true` 时强制重新导出 geolist |

GitHub Actions 使用 CZDB 时，在仓库 Actions Secrets 中配置 `CZDB_KEY`；`CZDB_FILE` 可作为变量或密钥配置。构建文件可从工作流运行页的 Artifact 或 Releases 获取。

### 公共制库流水线

两个数据源都输出 `geolist_v4.csv` / `geolist_v6.csv`，每行四列 `StartIP,EndIP,Region,ISP`，不带表头。CSV 通过标准 quoting 处理字段内的逗号。地域层级用 `>` 分隔。后续从 CSV 生成字典和段表的逻辑完全共用：

```text
build/czdb/geolist_v4.csv    build/geolite2/geolist_v4.csv
build/czdb/geolist_v6.csv    build/geolite2/geolist_v6.csv
         └─────── 共用 CSV 导入逻辑 ───────┘
             → ipregion.area / .isp / .v4 / .v6
             → ipregion.czdb.db 或 ipregion.geolite.db
```

两种来源使用各自的 `WORK_DIR`，因此 CSV 和中间文件互不覆盖。CZDB 原始地域文本先转换成独立 Region / ISP 字段；MaxMind 直接输出相同字段结构。公共入口是 `maker.ExportFromGeoLists`；正式库由 `maker.BuildDBFromDir` 写出。
