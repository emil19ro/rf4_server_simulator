package gameserver

import (
	"testing"

	"rf4server/internal/store"
)

// 上鱼弹窗鱼卡 f14(hpankiigdbj) 必须显示真实入账经验（含 xp_gain），
// 不能是裸 catchValue。用户反馈"+xx经验"偏小 3 倍，根因是 xp_gain=3
// 时旧实现只填了 catchValue（少乘 3）。这里直接锁定 buildKeepnet25 的
// 两条口径：有结算 XP 用结算值，无上下文回退 catchValue。
func TestKeepnetCardF14UsesRealXP(t *testing.T) {
	base := &store.KeepnetEntry{
		EchoGUID: "echo-f14-test",
		Species:  "perch",
		WeightG:  1000,
		LengthM:  0.3,
		Cat:      1,
		TS:       1734000000,
	}
	// 无结算上下文：f14 回退到 catchValue（估算值，>0）。
	fx := func(e *store.KeepnetEntry) uint32 {
		v := buildKeepnet25(e, "", 0, "")
		return v.Fields[14].U32()
	}
	fallback := fx(base)
	if fallback == 0 {
		t.Error("无 XP 时 f14 应回退到 catchValue 估算值，got 0")
	}

	// 有结算 XP（例如 catchValue×xp_gain=3 的真实经验）：f14 必须原样显示。
	withXP := *base
	withXP.XP = 12345
	got := fx(&withXP)
	if got != 12345 {
		t.Errorf("f14 应显示结算 XP=12345, got %d", got)
	}

	// U16 上限钳制：超过 0xffff 不回绕。
	big := *base
	big.XP = 100000
	if got := fx(&big); got != 0xffff {
		t.Errorf("f14 超 0xffff 应钳到 65535, got %d", got)
	}

	// 0 值走回退（不是显示 0）。
	zero := *base
	zero.XP = 0
	if got := fx(&zero); got != fallback {
		t.Errorf("XP=0 应回退 catchValue=%d, got %d", fallback, got)
	}
}

// 确认 proto.U32 构造的 Field 能被 U32() 正确读出（防止误用 Num 指针导致 0）。
func TestKeepnetCardF14FieldEncoding(t *testing.T) {
	v := buildKeepnet25(&store.KeepnetEntry{Species: "perch", WeightG: 800, XP: 777}, "", 0, "")
	if got := v.Fields[14].U32(); got != 777 {
		t.Errorf("f14 U32() 应为 777, got %d", got)
	}
}
