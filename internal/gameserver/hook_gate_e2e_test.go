package gameserver

import (
	"testing"

	"rf4server/internal/logging"
)

// 抬竿端的钩型几何惩罚必须与发鱼端的钩型筛选同源，这条约束此前只有中间量
// 断言（HookHoldP），闸门写错位置或只放开一半（solid 仍在抽样）测试依旧全绿。
// 这里整条走 14/11：3.3mm 钩 + 995g 鱼，档位比例开启（默认配置）时不得判嘬饵，
// 鱼必须真的挂上；筛选生效时同一尾鱼仍要被否决，证明闸门没有一刀切死。
func TestStrikeHookGateEndToEnd(t *testing.T) {
	cases := []struct {
		name         string
		spawnMatched bool
		gradeRatio   bool
		strength     string
		wantHooked   bool
	}{
		{name: "档位比例开启_未筛选_不惩罚", spawnMatched: false, gradeRatio: true, wantHooked: true},
		{name: "保底奖杯跳过筛选_不惩罚", spawnMatched: false, gradeRatio: false, strength: "2", wantHooked: true},
		{name: "软匹配生效_按几何惩罚", spawnMatched: true, gradeRatio: false, strength: "2", wantHooked: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := newDetachTestServer(t)
			setWeatherTestTunable(t, srv, tunableHookNibbleEnabled, "1")
			if tc.strength != "" {
				setWeatherTestTunable(t, srv, tunableHookSpawnMatchStrength, tc.strength)
			}
			grade := "0"
			if tc.gradeRatio {
				grade = "1"
			}
			setWeatherTestTunable(t, srv, "grade_ratio_enabled", grade)

			spec := gearPhysicsSpec{HookPresent: true, HookSize: 6, HookLengthMM: 3.3}
			fish := &RolledFish{FishGUID: newFishGUID(), Species: "c.carp", Grade: 2, WeightG: 995,
				HookSpawnMatched: tc.spawnMatched}
			// 固定随机源，确保筛选生效分支稳定命中 solidP/nibble 几何采样。
			srv.randFloat = fixedRolls(0.99)
			srv.applyHookBiteQuality(fish, spec)

			sess := newProbeSess(srv)
			srv.sessions[sess.ID] = sess
			st := srv.stateFor(sess.Userid)
			st.mu.Lock()
			st.GearGuid = "rod-hook-gate"
			st.Loc = "lvl_004_05"
			st.Bait = "dough_garlic"
			st.CastActive = true
			st.InWater = true
			st.Pending = fish
			st.PushSent = true
			st.Hooked = false
			st.Resolved = false
			st.RigType = 1
			st.mu.Unlock()
			t.Cleanup(func() {
				st.mu.Lock()
				if st.biteTimer != nil {
					st.biteTimer.Stop()
				}
				st.mu.Unlock()
			})

			if _, ok := hFishingHooked(&Ctx{Sess: sess, Main: 14, Sub: 11, Log: logging.Discard()}); !ok {
				t.Fatal("14/11 未处理")
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			if st.Hooked != tc.wantHooked {
				t.Fatalf("Hooked=%v，期望 %v（鱼 %s，BiteQuality=%q HookHoldP=%.3f）",
					st.Hooked, tc.wantHooked, fish.FishGUID, fish.BiteQuality, fish.HookHoldP)
			}
			if !tc.wantHooked && fish.BiteQuality != "nibble" {
				t.Fatalf("被否决的鱼必须标记为 nibble，实得 %q", fish.BiteQuality)
			}
			if tc.wantHooked && fish.BiteQuality != "solid" {
				t.Fatalf("挂上的鱼不得残留 nibble 标记，实得 %q", fish.BiteQuality)
			}
		})
	}
}
