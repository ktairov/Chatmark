# go-tex/math

This copy contains the build sources and font from upstream v0.68.0
(`88d2a065ae3095c8105e162d47015c5af89cf36c`).
Chatmark carries Plainmark’s patch to `assembleVertical` in `math.go` to place glyph parts from
bottom to top and advance after placing each glyph. This keeps extensible
braces continuous. The regression test is in `internal/mathrender`.
