# TestUI

`pkg/testui` 是可复用的 Go 单测断言与 Web 管理界面。

## 断言

常规断言使用与 testify 相近的调用形式：

```go
import (
    "wx_channel/pkg/testui/assert"
    "wx_channel/pkg/testui/require"
)

require.NoError(t, err)
assert.Equal(t, expected, actual)
```

复杂对象可使用递归字段比较。失败结果会输出结构化数据，TestUI
前端会按字段路径展示差异：

```go
testui.AssertStrictEqual(t, "download task", expected, actual)
```

比较支持 struct、指针、interface、map、slice、array 和标量组合。

## Web 界面

运行：

```shell
go run . test
```

默认打开 `http://127.0.0.1:2024`。页面可以浏览测试文件和用例、
直接执行单测，并展示原始输出与 `AssertStrictEqual` 的结构化差异。
