package textmerge

import (
	"reflect"
	"strings"
	"testing"
)

func lines(s ...string) string { return strings.Join(s, "\n") }

func merged(t *testing.T, base, mine, theirs string) string {
	t.Helper()
	chunks, conflict := Merge(base, mine, theirs)
	if conflict {
		t.Fatalf("Merge(%q, %q, %q) conflict = true, want false", base, mine, theirs)
	}
	return Text(chunks)
}

func TestMergeSeparateEdits(t *testing.T) {
	got := merged(t, lines("a", "b", "c", "d", "e"), lines("A", "b", "c", "d", "e"), lines("a", "b", "c", "d", "E", "f"))
	if want := lines("A", "b", "c", "d", "E", "f"); got != want {
		t.Errorf("Merge = %q, want %q", got, want)
	}
}

func TestMergeSameEditOnBothSides(t *testing.T) {
	mine := lines("a", "x")
	if got := merged(t, lines("a", "b"), mine, mine); got != mine {
		t.Errorf("Merge = %q, want %q", got, mine)
	}
}

func TestMergeConflict(t *testing.T) {
	chunks, conflict := Merge(lines("a", "b", "c"), lines("a", "mine", "c"), lines("a", "theirs", "c"))
	want := []Chunk{
		{Lines: []string{"a"}},
		{Conflict: true, Mine: []string{"mine"}, Theirs: []string{"theirs"}, At: 1},
		{Lines: []string{"c"}},
	}
	if !conflict || !reflect.DeepEqual(chunks, want) {
		t.Errorf("Merge = %+v, %v, want %+v, true", chunks, conflict, want)
	}
}

func TestMergeConflictWithADeletion(t *testing.T) {
	chunks, _ := Merge(lines("a", "b", "c"), lines("a", "c"), lines("a", "B", "c"))
	want := Chunk{Conflict: true, Mine: []string{}, Theirs: []string{"B"}, At: 1}
	if len(chunks) != 3 || !reflect.DeepEqual(chunks[1], want) {
		t.Errorf("Merge = %+v, want middle chunk %+v", chunks, want)
	}
}

func TestMergeInsertionsAtTheSamePlace(t *testing.T) {
	if _, conflict := Merge(lines("a", "b"), lines("a", "x", "b"), lines("a", "y", "b")); !conflict {
		t.Error("Merge(two insertions at one place) conflict = false, want true")
	}
}

func TestMergeDeletionAndDistantEdit(t *testing.T) {
	got := merged(t, lines("a", "b", "c", "d", "e", "f"), lines("a", "c", "d", "e", "f"), lines("a", "b", "c", "d", "e", "F"))
	if want := lines("a", "c", "d", "e", "F"); got != want {
		t.Errorf("Merge = %q, want %q", got, want)
	}
}

func TestMergeUnchangedTheirs(t *testing.T) {
	mine := lines("x", "y", "z")
	if got := merged(t, lines("a", "b"), mine, lines("a", "b")); got != mine {
		t.Errorf("Merge = %q, want %q", got, mine)
	}
}

func TestMergeCRLF(t *testing.T) {
	got := merged(t, "a\r\nb\r\nc", "a\nb\nC", "A\r\nb\r\nc")
	if want := lines("A", "b", "C"); got != want {
		t.Errorf("Merge = %q, want %q", got, want)
	}
}

func TestLCSLong(t *testing.T) {
	var a, b []string
	for i := 0; i < 3000; i++ {
		a = append(a, strings.Repeat("x", i%7)+string(rune('a'+i%26)))
		if i%10 != 0 {
			b = append(b, a[i])
		} else {
			b = append(b, "changed")
		}
	}
	if got, want := len(lcs(a, b)), 2700; got != want {
		t.Errorf("len(lcs) = %d, want %d", got, want)
	}
}

func TestMergeConflictAt(t *testing.T) {
	chunks, _ := Merge(lines("a", "b", "c", "d"), lines("a", "b", "x", "d"), lines("new", "a", "b", "y", "d"))
	for _, c := range chunks {
		if c.Conflict && c.At != 3 {
			t.Errorf("Merge conflict At = %d, want 3", c.At)
		}
	}
}

func TestBlameLines(t *testing.T) {
	got, _ := Blame([]string{lines("a", "b", "c"), lines("a", "B", "c"), lines("a", "B", "c", "d")})
	want := [][]int{nil, {1}, nil, {2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Blame lines = %v, want %v", got, want)
	}
}

func TestBlameRewriteKeepsEarlierAuthor(t *testing.T) {
	got, _ := Blame([]string{lines("a", "b"), lines("a", "B"), lines("a", "BB")})
	if want := []int{2, 1}; !reflect.DeepEqual(got[1], want) {
		t.Errorf("Blame lines[1] = %v, want %v", got[1], want)
	}
}

func TestBlameDeletion(t *testing.T) {
	_, gaps := Blame([]string{lines("a", "b", "c"), lines("a", "c")})
	if want := []int{1}; !reflect.DeepEqual(gaps[1], want) {
		t.Errorf("Blame gaps[1] = %v, want %v", gaps[1], want)
	}
	if gaps[0] != nil || gaps[2] != nil {
		t.Errorf("Blame gaps = %v, want only gaps[1] set", gaps)
	}
}
