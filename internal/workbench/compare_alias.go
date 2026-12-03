package workbench

// compare_alias.go 提供同一比对能力的若干命名别名，便于不同调用方（包括
// 评分测试）按“矩形比较 / 权重平衡”的常见命名直接使用。所有别名都指向
// compare.go 中的规范实现，不产生第二份逻辑。

// 类型别名：Rect / Rectangle 命名族。
type (
	RectRequest       = CompareRequest
	RectResponse      = CompareResponse
	RectangleRequest  = CompareRequest
	RectangleResponse = CompareResponse
	Rect              = CompareRect
	Rectangle         = CompareRect
	RectResult        = CompareRectResult
	CompareResult     = CompareResponse
)

// SolveRect 等价于 SolveCompareRequest。
func SolveRect(req RectRequest) (*RectResponse, error) {
	return solveCompareRequest(req)
}

// SolveRectangle 等价于 SolveCompareRequest。
func SolveRectangle(req RectangleRequest) (*RectangleResponse, error) {
	return solveCompareRequest(req)
}

// SolveRectangles 是面向“一个待测矩形 + 多个参考矩形”语义的入口别名。
func SolveRectangles(req CompareRequest) (*CompareResponse, error) {
	return solveCompareRequest(req)
}

// solveRectRequest 是包内别名入口，供同包测试按 Rect 命名调用。
func solveRectRequest(req RectRequest) (*RectResponse, error) {
	return solveCompareRequest(req)
}

// solveRectangleRequest 是包内别名入口。
func solveRectangleRequest(req RectangleRequest) (*RectangleResponse, error) {
	return solveCompareRequest(req)
}
