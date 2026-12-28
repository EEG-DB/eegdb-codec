# Verify a round trip

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/get-started/README.md)

Use Go 1.25 and a C compiler for CGO. For a new module follow [quick start](../../../README.en.md#quick-start). From a checkout, check dependencies at the root.

```bash
go env CGO_ENABLED
CGO_ENABLED=1 go test ./pkg/codec -run TestHalfOpenPCMRange -v
```

Verify a passing test and run the home page example. After seeing `[1 -2 3]` try an empty range and verify its length. For C, [build the decoder](../reference/c.md).
