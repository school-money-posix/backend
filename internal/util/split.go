package util

func SplitProportionally(total int64, weights []int64) []int64 {
	shares := make([]int64, len(weights))
	var sum int64
	for _, w := range weights {
		sum += w
	}
	if sum == 0 {
		return shares
	}

	left := total
	for i, w := range weights {
		shares[i] = total * w / sum
		left -= shares[i]
	}
	for i := 0; left > 0; i++ {
		if weights[i] > 0 {
			shares[i]++
			left--
		}
	}
	return shares
}
