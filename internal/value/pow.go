package value

// Pow returns a^r, the base-a exponential of r.
func Pow[T int | int64 | uint](a, r T) T {
	if r == 0 {
		return 1
	}

	if a == 0 {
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
