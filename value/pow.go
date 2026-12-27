package value

// Pow returns a^r for nonnegative r, including 0^0 = 1.
func Pow[T int | int64 | uint](a, r T) T {
	if a == 0 && r != 0 {
		return 0
	}

	// exponentiation by squaring
	p := T(1)
	for r > 0 {
		if r&1 == 1 {
			p = p * a
		}

		a = a * a
		r >>= 1
	}

	return p
}
