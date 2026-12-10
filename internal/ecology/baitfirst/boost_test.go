package baitfirst

import "testing"

func TestBoostTierAndBase(t *testing.T) {
	for _, tc := range []struct {
		weight float64
		rarity int64
		base   float64
	}{
		{5, 1, 6}, {5.01, 2, 8}, {12, 2, 8}, {12.01, 4, 15}, {100, 4, 15},
	} {
		if got := RarityClassForWeight(tc.weight); got != tc.rarity {
			t.Fatalf("weight=%v rarity=%d, want %d", tc.weight, got, tc.rarity)
		}
		if got := BoostBaseForRarity(tc.rarity); got != tc.base {
			t.Fatalf("rarity=%d base=%v, want %v", tc.rarity, got, tc.base)
		}
	}
}

func TestDielCurveSum(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want float64
	}{
		{`[1,0.5,0.2,0.3]`, 2},
		{`[-1,2,0.5,0.5]`, 2},
		{`[1,1,1,1]`, 4},
		{`[0,0,0,0]`, 4},
		{`[1,0.5,0.2]`, 4},
		{`not-json`, 4},
		{``, 4},
	} {
		if got := DielCurveSum(tc.raw); got != tc.want {
			t.Fatalf("DielCurveSum(%s)=%v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestHotspotBoostFor(t *testing.T) {
	for _, tc := range []struct {
		weight float64
		curve  string
		boost  float64
		rarity int64
	}{
		{10, `[1,0.5,0.2,0.3]`, 4, 2},
		{50, `[1,1,1,1]`, 3.75, 4},
		{4, `bad`, 1.5, 1},
		{3, `[1,0.64,0.9,0.67]`, 1.87, 1},
		// 手算核对：ruffe_n 权重 7、昼夜四项和 1.59 → 8÷1.59=5.03；
		// 全天活跃鱼权重 35、四项和 4 → 15÷4=3.75。
		{7, `[1,0.36,0.09,0.14]`, 5.03, 2},
		{35, `[1,1,1,1]`, 3.75, 4},
	} {
		boost, rarity := HotspotBoostFor(tc.weight, tc.curve)
		t.Logf("手算核对 weight=%v curve=%s dielSum=%v base=%v boost=%v rarity=%d",
			tc.weight, tc.curve, DielCurveSum(tc.curve), BoostBaseForRarity(rarity), boost, rarity)
		if boost != tc.boost || rarity != tc.rarity {
			t.Fatalf("weight=%v curve=%s boost=%v rarity=%d, want %v/%d",
				tc.weight, tc.curve, boost, rarity, tc.boost, tc.rarity)
		}
	}
}
