package app

// m2If is c ? a : b.
func m2If[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}
