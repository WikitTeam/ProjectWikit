// Package textmerge merges two line-based edits made from the same original.
package textmerge

import "strings"

type Chunk struct {
	Lines    []string
	Conflict bool
	Mine     []string
	Theirs   []string
	At       int
}

func Merge(base, mine, theirs string) (chunks []Chunk, conflict bool) {
	o, a, b := split(base), split(mine), split(theirs)
	ma, mb := matches(o, a), matches(o, b)

	keep := func(lines []string) {
		if len(lines) == 0 {
			return
		}
		if n := len(chunks); n > 0 && !chunks[n-1].Conflict {
			chunks[n-1].Lines = append(chunks[n-1].Lines, lines...)
			return
		}
		chunks = append(chunks, Chunk{Lines: append([]string(nil), lines...)})
	}

	io, ia, ib := 0, 0, 0
	for {
		i := io
		for i < len(o) && !(ma[i] >= ia && mb[i] >= ib) {
			i++
		}
		if i == io && i < len(o) && ma[i] == ia && mb[i] == ib {
			keep(o[i : i+1])
			io, ia, ib = i+1, ia+1, ib+1
			continue
		}
		ea, eb := len(a), len(b)
		if i < len(o) {
			ea, eb = ma[i], mb[i]
		}
		oc, ac, bc := o[io:i], a[ia:ea], b[ib:eb]
		switch {
		case equal(ac, oc):
			keep(bc)
		case equal(bc, oc), equal(ac, bc):
			keep(ac)
		default:
			conflict = true
			chunks = append(chunks, Chunk{
				Conflict: true,
				Mine:     append([]string{}, ac...),
				Theirs:   append([]string{}, bc...),
				At:       ib,
			})
		}
		if i >= len(o) {
			break
		}
		io, ia, ib = i, ea, eb
	}
	return chunks, conflict
}

// A deletion leaves no line to carry its author, so the versions that deleted
// text are kept in the gap where it used to be.
func Blame(versions []string) (lines, gaps [][]int) {
	cur := split(versions[0])
	lines, gaps = make([][]int, len(cur)), make([][]int, len(cur)+1)
	for v := 1; v < len(versions); v++ {
		next := split(versions[v])
		nl, ng := make([][]int, len(next)), make([][]int, len(next)+1)
		pi, ci := 0, 0
		for _, p := range append(lcs(cur, next), [2]int{len(cur), len(next)}) {
			if p[0] > pi || p[1] > ci {
				touched := []int{v}
				for k := pi; k < p[0]; k++ {
					touched = union(touched, lines[k])
				}
				for k := pi; k <= p[0]; k++ {
					touched = union(touched, gaps[k])
				}
				if p[1] > ci {
					for k := ci; k < p[1]; k++ {
						nl[k] = touched
					}
				} else {
					ng[ci] = union(ng[ci], touched)
				}
			} else {
				ng[ci] = union(ng[ci], gaps[pi])
			}
			if p[0] < len(cur) {
				nl[p[1]] = lines[p[0]]
			}
			pi, ci = p[0]+1, p[1]+1
		}
		cur, lines, gaps = next, nl, ng
	}
	return lines, gaps
}

func union(x, y []int) []int {
	out := append([]int(nil), x...)
	for _, n := range y {
		found := false
		for _, m := range out {
			if m == n {
				found = true
				break
			}
		}
		if !found {
			out = append(out, n)
		}
	}
	return out
}

func Text(chunks []Chunk) string {
	var lines []string
	for _, c := range chunks {
		lines = append(lines, c.Lines...)
	}
	return strings.Join(lines, "\n")
}

func split(s string) []string {
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func equal(x, y []string) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// A line of o that was removed in x maps to -1.
func matches(o, x []string) []int {
	m := make([]int, len(o))
	for i := range m {
		m[i] = -1
	}
	for _, p := range lcs(o, x) {
		m[p[0]] = p[1]
	}
	return m
}

// Beyond this many differing lines the two texts are treated as unrelated, so
// a page rewritten from scratch costs a conflict rather than gigabytes.
const maxEdits = 4000

func lcs(a, b []string) [][2]int {
	var pairs [][2]int
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pairs = append(pairs, [2]int{pre, pre})
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	for _, p := range myers(a[pre:len(a)-suf], b[pre:len(b)-suf]) {
		pairs = append(pairs, [2]int{p[0] + pre, p[1] + pre})
	}
	for i := suf; i > 0; i-- {
		pairs = append(pairs, [2]int{len(a) - i, len(b) - i})
	}
	return pairs
}

// Myers' algorithm keeps memory near the square of the change rather than the
// product of both lengths, which matters on pages thousands of lines long.
func myers(a, b []string) [][2]int {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return nil
	}
	max := n + m
	if max > 2*maxEdits {
		max = 2 * maxEdits
	}
	off := max + 1
	v := make([]int, 2*max+3)
	var trace [][]int
	for d := 0; d <= max; d++ {
		snapshot := make([]int, 2*d+3)
		copy(snapshot, v[off-d-1:off+d+2])
		trace = append(trace, snapshot)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[off+k] = x
			if x >= n && y >= m {
				return backtrack(trace, a, b, d)
			}
		}
	}
	return nil
}

// Each snapshot holds diagonals -d-1 through d+1 of the round before d.
func backtrack(trace [][]int, a, b []string, d int) [][2]int {
	var pairs [][2]int
	x, y := len(a), len(b)
	for ; d > 0; d-- {
		v := trace[d]
		at := func(k int) int { return v[k+d+1] }
		k := x - y
		var prev int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			prev = k + 1
		} else {
			prev = k - 1
		}
		px := at(prev)
		py := px - prev
		for x > px && y > py {
			x, y = x-1, y-1
			pairs = append(pairs, [2]int{x, y})
		}
		x, y = px, py
	}
	for x > 0 && y > 0 {
		x, y = x-1, y-1
		pairs = append(pairs, [2]int{x, y})
	}
	for i, j := 0, len(pairs)-1; i < j; i, j = i+1, j-1 {
		pairs[i], pairs[j] = pairs[j], pairs[i]
	}
	return pairs
}
