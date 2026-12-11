package protoreserved

import (
	"cmp"
	"slices"
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"
)

type interval struct {
	start protoreflect.FieldNumber
	end   protoreflect.FieldNumber
}

func mergeIntervals(ranges []interval) []interval {
	slices.SortFunc(ranges, func(a, b interval) int {
		return cmp.Compare(a.start, b.start)
	})
	merged := ranges[:0]
	for _, r := range ranges {
		if len(merged) == 0 || merged[len(merged)-1].end < r.start {
			merged = append(merged, r)
			continue
		}
		last := &merged[len(merged)-1]
		last.end = max(last.end, r.end)
	}
	return merged
}

func uncoveredIntervals(required interval, allowed []interval) []interval {
	var uncovered []interval
	start := required.start
	first := sort.Search(len(allowed), func(i int) bool { return allowed[i].end > start })
	for _, r := range allowed[first:] {
		if r.start >= required.end {
			break
		}
		if start < r.start {
			uncovered = append(uncovered, interval{start: start, end: r.start})
		}
		start = max(start, r.end)
		if start >= required.end {
			return uncovered
		}
	}
	if start < required.end {
		uncovered = append(uncovered, interval{start: start, end: required.end})
	}
	return uncovered
}
