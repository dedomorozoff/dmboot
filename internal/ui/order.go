package ui

// Pure helpers for BootOrder manipulation. They never touch efibootmgr,
// only compute the next state of the order list.

type moveResult int

const (
	moved moveResult = iota
	alreadyAtEdge
	notInOrder
)

// moveInOrder shifts num within order by delta (-1 up, +1 down) and returns
// the new order. When num is absent, returns (nil, notInOrder); when the move
// would go past the edge, returns (nil, alreadyAtEdge).
func moveInOrder(order []string, num string, delta int) ([]string, moveResult) {
	i := indexOf(order, num)
	if i < 0 {
		return nil, notInOrder
	}
	j := i + delta
	if j < 0 || j >= len(order) {
		return nil, alreadyAtEdge
	}
	out := append([]string{}, order...)
	out[i], out[j] = out[j], out[i]
	return out, moved
}

// appendToOrder adds num to the end of the order (copy).
func appendToOrder(order []string, num string) []string {
	out := append([]string{}, order...)
	return append(out, num)
}

// moveToFront makes num the default (head of order) and reports whether it
// was already there.
func moveToFront(order []string, num string) ([]string, bool) {
	if len(order) > 0 && order[0] == num {
		return nil, true
	}
	out := []string{num}
	for _, n := range order {
		if n != num {
			out = append(out, n)
		}
	}
	return out, false
}
