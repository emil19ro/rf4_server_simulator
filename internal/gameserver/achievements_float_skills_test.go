package gameserver

import (
	"testing"

	"rf4server/internal/store"
)

// 106/108 浮钓技能解锁型能力：按熟练度阈值 + 玩法口径判定。

func TestFloatBobberIsGlow(t *testing.T) {
	glow := &store.ItemDef{AttrsJSON: `{"fopbhlmkcpe":1,"neolnaefemk":true}`}
	plain := &store.ItemDef{AttrsJSON: `{"fopbhlmkcpe":1,"neolnaefemk":false}`}
	missing := &store.ItemDef{AttrsJSON: `{"fopbhlmkcpe":3}`}
	if !floatBobberIsGlow(glow) {
		t.Error("neolnaefemk=true 应判为发光浮标")
	}
	if floatBobberIsGlow(plain) {
		t.Error("neolnaefemk=false 不应判为发光浮标")
	}
	if floatBobberIsGlow(missing) {
		t.Error("无标记不应判为发光浮标")
	}
}

func TestIsSandwichBaits(t *testing.T) {
	cases := []struct {
		baits []string
		want  bool
	}{
		{[]string{"worm_01", "muckworm"}, true}, // 两种普通虫饵 = 三明治
		{[]string{"worm_01"}, false},
		{[]string{"worm_01", "worm_01"}, false}, // 同种不算两种
		{[]string{"", "worm_01"}, false},
		{nil, false},
	}
	for _, c := range cases {
		if got := isSandwichBaits(c.baits); got != c.want {
			t.Errorf("isSandwichBaits(%v) = %v, want %v", c.baits, got, c.want)
		}
	}
}

func TestAchievement106Sandwich(t *testing.T) {
	const uid = int64(1000052)
	env := newDLineTestEnv(t, uid)
	registerAchievementHandlers(env.srv.dispatch)

	// 熟练度 79 + 两种饵：不亮（三明治要求 80）。
	env.srv.evaluateAchievements(env.ctx(14, 4, nil), achievementEvent{
		Kind: evFishLanded, WeightG: 300, RigType: 1,
		FloatMastery: 79, SandwichBaits: true,
	})
	if got := achievementsByID(t, env.invoke(t, 3, 3, nil))[106].unlocked; got {
		t.Error("浮钓熟练度 79 不应点亮 106")
	}

	// 熟练度 80 + 两种饵：亮。
	env.srv.evaluateAchievements(env.ctx(14, 4, nil), achievementEvent{
		Kind: evFishLanded, WeightG: 300, RigType: 1,
		FloatMastery: 80, SandwichBaits: true,
	})
	if !achievementsByID(t, env.invoke(t, 3, 3, nil))[106].unlocked {
		t.Error("浮钓熟练度 80 + 三明治应点亮 106")
	}
}

func TestAchievement108GlowBobber(t *testing.T) {
	const uid = int64(1000053)
	env := newDLineTestEnv(t, uid)
	registerAchievementHandlers(env.srv.dispatch)

	// 熟练度 24 + 发光浮标：不亮（夜光要求 25）。
	env.srv.evaluateAchievements(env.ctx(14, 4, nil), achievementEvent{
		Kind: evFishLanded, WeightG: 300, RigType: 1,
		FloatMastery: 24, GlowBobber: true,
	})
	if got := achievementsByID(t, env.invoke(t, 3, 3, nil))[108].unlocked; got {
		t.Error("浮钓熟练度 24 不应点亮 108")
	}

	// 熟练度 25 + 发光浮标：亮。
	env.srv.evaluateAchievements(env.ctx(14, 4, nil), achievementEvent{
		Kind: evFishLanded, WeightG: 300, RigType: 1,
		FloatMastery: 25, GlowBobber: true,
	})
	if !achievementsByID(t, env.invoke(t, 3, 3, nil))[108].unlocked {
		t.Error("浮钓熟练度 25 + 发光浮标应点亮 108")
	}
}
