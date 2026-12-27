package radartiles

import "math/bits"

// stdSort is the libstdc++ std::sort (introsort with median-of-three pivots, insertion sort for
// the last 16 elements, heap sort at the depth limit), step for step. The research code sorts the
// surfaces of a column and a tile with std::sort, which is not stable: the order of equal heights
// decides which surface a rule sees next. Using the same steps keeps those decisions identical.
func stdSort[T any](a []T, less func(x, y T) bool) {
	n := len(a)
	if n < 2 {
		return
	}
	introLoop(a, 0, n, 2*(bits.Len(uint(n))-1), less)
	finalInsertionSort(a, less)
}

const stdThreshold = 16

func introLoop[T any](a []T, first, last, depth int, less func(x, y T) bool) {
	for last-first > stdThreshold {
		if depth == 0 {
			partialSort(a, first, last, less)
			return
		}
		depth--
		cut := unguardedPartitionPivot(a, first, last, less)
		introLoop(a, cut, last, depth, less)
		last = cut
	}
}

func unguardedPartitionPivot[T any](a []T, first, last int, less func(x, y T) bool) int {
	mid := first + (last-first)/2
	moveMedianToFirst(a, first, first+1, mid, last-1, less)
	return unguardedPartition(a, first+1, last, first, less)
}

func moveMedianToFirst[T any](a []T, result, x, y, z int, less func(p, q T) bool) {
	switch {
	case less(a[x], a[y]):
		switch {
		case less(a[y], a[z]):
			a[result], a[y] = a[y], a[result]
		case less(a[x], a[z]):
			a[result], a[z] = a[z], a[result]
		default:
			a[result], a[x] = a[x], a[result]
		}
	case less(a[x], a[z]):
		a[result], a[x] = a[x], a[result]
	case less(a[y], a[z]):
		a[result], a[z] = a[z], a[result]
	default:
		a[result], a[y] = a[y], a[result]
	}
}

func unguardedPartition[T any](a []T, first, last, pivot int, less func(x, y T) bool) int {
	for {
		for less(a[first], a[pivot]) {
			first++
		}
		last--
		for less(a[pivot], a[last]) {
			last--
		}
		if first >= last {
			return first
		}
		a[first], a[last] = a[last], a[first]
		first++
	}
}

func finalInsertionSort[T any](a []T, less func(x, y T) bool) {
	n := len(a)
	if n > stdThreshold {
		insertionSort(a, 0, stdThreshold, less)
		for i := stdThreshold; i < n; i++ {
			unguardedLinearInsert(a, i, less)
		}
	} else {
		insertionSort(a, 0, n, less)
	}
}

func insertionSort[T any](a []T, first, last int, less func(x, y T) bool) {
	for i := first + 1; i < last; i++ {
		if less(a[i], a[first]) {
			v := a[i]
			copy(a[first+1:i+1], a[first:i])
			a[first] = v
		} else {
			unguardedLinearInsert(a, i, less)
		}
	}
}

func unguardedLinearInsert[T any](a []T, last int, less func(x, y T) bool) {
	v := a[last]
	next := last - 1
	for less(v, a[next]) {
		a[last] = a[next]
		last = next
		next--
	}
	a[last] = v
}

// partialSort is std::__partial_sort(first, last, last): heap select, then sort the heap.
func partialSort[T any](a []T, first, last int, less func(x, y T) bool) {
	middle := last
	makeHeap(a, first, middle, less)
	for i := middle; i < last; i++ {
		if less(a[i], a[first]) {
			popHeap(a, first, middle, i, less)
		}
	}
	for last2 := middle; last2-first > 1; {
		last2--
		popHeap(a, first, last2, last2, less)
	}
}

func makeHeap[T any](a []T, first, last int, less func(x, y T) bool) {
	n := last - first
	if n < 2 {
		return
	}
	parent := (n - 2) / 2
	for {
		v := a[first+parent]
		adjustHeap(a, first, parent, n, v, less)
		if parent == 0 {
			return
		}
		parent--
	}
}

func adjustHeap[T any](a []T, first, hole, n int, v T, less func(x, y T) bool) {
	top := hole
	second := hole
	for second < (n-1)/2 {
		second = 2 * (second + 1)
		if less(a[first+second], a[first+second-1]) {
			second--
		}
		a[first+hole] = a[first+second]
		hole = second
	}
	if n&1 == 0 && second == (n-2)/2 {
		second = 2 * (second + 1)
		a[first+hole] = a[first+second-1]
		hole = second - 1
	}
	pushHeap(a, first, hole, top, v, less)
}

func pushHeap[T any](a []T, first, hole, top int, v T, less func(x, y T) bool) {
	parent := (hole - 1) / 2
	for hole > top && less(a[first+parent], v) {
		a[first+hole] = a[first+parent]
		hole = parent
		parent = (hole - 1) / 2
	}
	a[first+hole] = v
}

// popHeap moves the top of the heap [first, last) to position result and re-heaps the rest.
func popHeap[T any](a []T, first, last, result int, less func(x, y T) bool) {
	v := a[result]
	a[result] = a[first]
	adjustHeap(a, first, 0, last-first, v, less)
}
