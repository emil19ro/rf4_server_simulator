package gameserver

import (
	"context"
	"testing"
)

// 结算弹窗「放生」按钮旁的 +xx XP 来自 813.f7(iageilabecd)，不是银币分。
// 用户实测：真实经验 193358、release_xp_ratio=1，气泡却显示 +90（=银币分），
// 根因是旧版把 f7 填成了 silverCents。这里锁定 f7 = 结算经验 × release_xp_ratio。
func TestReleaseXPPreviewCardF7(t *testing.T) {
	env := newDLineTestEnv(t, 1000001)
	// release_xp_ratio=1：气泡应等于结算经验。
	if _, err := env.db.SQL.Exec(`INSERT INTO tunables(key,value) VALUES('release_xp_ratio','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		t.Fatal(err)
	}

	f := &RolledFish{Species: "wa_bream", Grade: 4, WeightG: 901, LengthM: 0.42, XP: 193358}
	r := &settleXpResult{totalXP: 193358, baseXP: 193358, skillID: 3, skillGain: 0.2}
	v := env.srv.buildSettle813(context.Background(), 1000001, f, r)
	if got := v.Fields[7].U32(); got != 193358 {
		t.Errorf("buildSettle813 f7 应=193358(release_xp_ratio=1), got %d", got)
	}

	// f14（圈内 XP）是 U16，超过 65535 会钳制（防溢出回绕）；193358 应被钳到 65535。
	keep25 := v.Fields[9].Val
	if keep25 == nil {
		t.Fatal("813.f9 keep25 缺失")
	}
	if got := keep25.Fields[14].U32(); got != 0xffff {
		t.Errorf("f14 超 U16 上限应钳到 65535, got %d", got)
	}

	// 在 U16 范围内用独立 env 验证 ratio=1 时 f7==f14（两条路径口径一致）。
	envSmall := newDLineTestEnv(t, 1000005)
	if _, err := envSmall.db.SQL.Exec(`INSERT INTO tunables(key,value) VALUES('release_xp_ratio','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		t.Fatal(err)
	}
	fs := &RolledFish{Species: "c.roach", Grade: 3, WeightG: 1404, XP: 12630}
	rs := &settleXpResult{totalXP: 12630, baseXP: 12630, skillID: 3}
	vs := envSmall.srv.buildSettle813(context.Background(), 1000005, fs, rs)
	f7 := vs.Fields[7].U32()
	f14 := vs.Fields[9].Val.Fields[14].U32()
	if f7 != 12630 || f14 != 12630 {
		t.Errorf("ratio=1 且未超 U16 时 f7/f14 应=12630, got f7=%d f14=%d", f7, f14)
	}

	// release_xp_ratio=0.5 的比例语义用独立 env 验证（tunable 缓存 30s，不能在同一 env 内改 DB 后立即生效）。
	env2 := newDLineTestEnv(t, 1000004)
	if _, err := env2.db.SQL.Exec(`INSERT INTO tunables(key,value) VALUES('release_xp_ratio','0.5')
		ON CONFLICT(key) DO UPDATE SET value='0.5'`); err != nil {
		t.Fatal(err)
	}
	if got := releaseXPForCard(env2.srv, 193358); got != 96679 {
		t.Errorf("release_xp_ratio=0.5 时预览应=96679, got %d", got)
	}
}

// 防止把银币分误填回 f7：901g 鲷鱼银币分=90，绝不能出现在 f7。
func TestReleaseXPPreviewNeverSilverCents(t *testing.T) {
	env := newDLineTestEnv(t, 1000003)
	if _, err := env.db.SQL.Exec(`INSERT INTO tunables(key,value) VALUES('release_xp_ratio','1')
		ON CONFLICT(key) DO UPDATE SET value='1'`); err != nil {
		t.Fatal(err)
	}
	f := &RolledFish{Species: "wa_bream", Grade: 4, WeightG: 901, XP: 193358}
	r := &settleXpResult{totalXP: 193358, baseXP: 193358, skillID: 3}
	v := env.srv.buildSettle813(context.Background(), 1000003, f, r)
	if got := v.Fields[7].U32(); got == 90 {
		t.Error("f7 又填回了银币分 90，这是原 bug")
	}
}
