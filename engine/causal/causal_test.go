package causal

import (
	"reflect"
	"testing"
	"time"
)

func TestPrecedes(t *testing.T) {
	cases := []struct {
		a, b VectorClock
		want bool
	}{
		{VectorClock{"x": 1}, VectorClock{"x": 2}, true},
		{VectorClock{"x": 1}, VectorClock{"x": 1}, false},                 // equal
		{VectorClock{"x": 1}, VectorClock{"x": 1, "y": 1}, true},          // b has an extra key
		{VectorClock{"x": 1, "y": 0}, VectorClock{"x": 1}, false},         // zero counts as missing
		{VectorClock{"x": 2, "y": 1}, VectorClock{"x": 1, "y": 2}, false}, // concurrent
		{VectorClock{}, VectorClock{"x": 1}, true},
		{VectorClock{"x": 1}, VectorClock{}, false},
	}
	for _, c := range cases {
		if got := c.a.Precedes(c.b); got != c.want {
			t.Errorf("%v < %v = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestClockWireFormat(t *testing.T) {
	c := VectorClock{"b#2": 3, "a#1": 1}
	s := c.Format()
	if s != "a#1:1,b#2:3" {
		t.Fatalf("Format = %q", s)
	}
	back, err := ParseClock(s)
	if err != nil || !reflect.DeepEqual(back, c) {
		t.Fatalf("round trip: %v %v", back, err)
	}
	if _, err := ParseClock("a:x"); err == nil {
		t.Error("bad counter accepted")
	}
}

func TestFakeReconstructorOrderDoesNotMatter(t *testing.T) {
	spans := []Span{
		{SpanID: "root"},
		{SpanID: "a", ParentSpanID: "root"},
		{SpanID: "b", ParentSpanID: "a"},
		{SpanID: "c", ParentSpanID: "a"},
	}
	edgesFor := func(order []int) map[string]string {
		st := NewTraceState("t", "trace")
		got := map[string]string{}
		var f FakeReconstructor
		for _, i := range order {
			var em []Emit
			st, em = f.Apply(st, spans[i])
			for _, e := range em {
				if e.Kind == EmitEdge {
					got[e.Edge.To] = e.Edge.From
				}
			}
		}
		return got
	}
	want := edgesFor([]int{0, 1, 2, 3})
	for _, order := range [][]int{{3, 2, 1, 0}, {2, 0, 3, 1}, {1, 3, 0, 2}} {
		if got := edgesFor(order); !reflect.DeepEqual(got, want) {
			t.Errorf("order %v: %v, want %v", order, got, want)
		}
	}
}

func TestFakeReconstructorSealsWhenIdle(t *testing.T) {
	f := FakeReconstructor{IdleSeal: 10 * time.Second}
	st := NewTraceState("t", "trace")
	t0 := time.Unix(1000, 0)
	st.Arrival = t0
	st, _ = f.Apply(st, Span{SpanID: "a"})
	if _, em := f.OnTimer(st, t0.Add(5*time.Second)); len(em) != 0 {
		t.Fatal("sealed too early")
	}
	st, em := f.OnTimer(st, t0.Add(11*time.Second))
	if len(em) != 1 || em[0].Kind != EmitSealed || !st.Sealed {
		t.Fatalf("did not seal: %+v", em)
	}
	if _, em := f.Apply(st, Span{SpanID: "late"}); em != nil {
		t.Error("span after seal should be ignored by the fake")
	}
}
