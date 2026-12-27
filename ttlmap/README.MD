## TTLMap

基于 `sync.Map` 的并发缓存。小顶堆按过期时间排序，计时器唤醒后清理到期的键。重复设置同一个键时，以最后一次设置的过期时间为准。TTL 小于或等于 0 时默认为 24 小时。

```go
import (
    "fmt"
    "time"

    "github.com/penndev/gopkg/ttlmap"
)

func example() {
    tm := ttlmap.New()
    tm.Set("gopkg", "message", 5*time.Second)
    value, ok := tm.Get("gopkg")
    fmt.Println(value, ok) // message true
}
```
