package jsonvalue

import "testing"

func TestSameSetting_MatchesOneNumberDecodedByDifferentFormats(t *testing.T) {
	t.Parallel()
	if !SameSetting(int64(3), float64(3)) || !SameSetting(map[string]any{"n": 3}, map[string]any{"n": float64(3)}) {
		t.Fatal("one number in two Go types should compare equal")
	}
	if SameSetting(3, "3") {
		t.Fatal("a number and a string should differ")
	}
}

func TestSameScalar_MatchesTwoAbsentValuesAndEqualScalarsOnly(t *testing.T) {
	t.Parallel()
	if !SameScalar(nil, nil) || !SameScalar("high", "high") {
		t.Fatal("two absent values and two equal strings should match")
	}
	if SameScalar(nil, "high") || SameScalar(int64(1), 1) {
		t.Fatal("an absent value or another numeric type should differ")
	}
}
