# 验证首次往返

[文档目录](../../../README.md#文档目录) · [English](../../en/get-started/README.md)

使用 Go 1.25 和支持 CGO 的 C 编译器。新项目按[快速开始](../../../README.md#快速开始)安装。已有源码时，从仓库根目录检查依赖。

```bash
go env CGO_ENABLED
CGO_ENABLED=1 go test ./pkg/codec -run TestHalfOpenPCMRange -v
```

确认测试通过，再运行首页程序。输出 `[1 -2 3]` 后改为空范围，核对返回长度。C 项目先构建[解码库](../reference/c.md)。
