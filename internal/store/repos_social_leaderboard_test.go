package store

import (
	"slices"
	"testing"
)

// 用 bait 标记各条渔获，确保同重同一时间时仍能区分插入顺序。
type rankingFixture struct {
	fish, bait string
	weight     int64
	ts         float64
	tackle     int64
}

func checkLeaderboard(t *testing.T, rows []rankingFixture, cases []rankingCase) {
	t.Helper()
	db := openSocialTestDB(t)
	if _, err := db.SQL.Exec(`INSERT INTO profile(uid,name) VALUES(101,'angler')`); err != nil {
		t.Fatal(err)
	}
	byBait := make(map[string]LeaderboardCatch)
	for _, r := range rows {
		c := LeaderboardCatch{FishKey: r.fish, Bait: r.bait, WeightG: r.weight, TS: r.ts, LocLevel: "level_lb", XP: 10, UID: 101, UserName: "angler"}
		if r.fish == "roach" {
			// 找不到玩家资料的渔获仍参与排名。
			c.UID, c.UserName = 102, ""
		}
		_, err := db.SQL.Exec(`INSERT INTO catch_log(ts,fish_key,weight_g,source,bait,xp,loc_level,uid,tackle_cat)
            VALUES(?,?,?,'keep',?,?,?,?,?)`, c.TS, c.FishKey, c.WeightG, c.Bait, c.XP, c.LocLevel, c.UID, r.tackle)
		if err != nil {
			t.Fatal(err)
		}
		byBait[c.Bait] = c
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := db.LeaderboardCatches(t.Context(), tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			var want []LeaderboardCatch
			for _, key := range tc.want {
				c, ok := byBait[key]
				if !ok {
					t.Fatalf("未定义测试渔获 %q", key)
				}
				want = append(want, c)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("排行榜 = %+v，期望 %+v", got, want)
			}
		})
	}
}

type rankingCase struct {
	name   string
	filter LeaderboardFilter
	want   []string
}

func TestLeaderboardCatchesMaxFish(t *testing.T) {
	// 故意打乱插入顺序。空鱼种、过期记录和其他钓法不能预占名额。
	rows := []rankingFixture{
		{"charlie", "c", 990, 1220, 1},
		{"bravo", "b1", 950, 1210, 1},
		{"bravo", "b2", 850, 1310, 1},
		{"alpha", "a", 900, 1200, 1},
		{"aaa_old", "old", 5000, 500, 1},
		{"aab_other", "other", 4000, 2000, 3},
		{"", "empty", 99999, 2000, 1},
	}
	all := []string{"other", "a", "b1", "b2", "c"}
	checkLeaderboard(t, rows, []rankingCase{
		{"按鱼种而非重量取前两种", LeaderboardFilter{SinceTS: 1000, TackleCat: -1, PerFishLimit: 1, MaxFish: 2}, []string{"other", "a"}},
		{"筛选后取前两种且保留末组全部名次", LeaderboardFilter{SinceTS: 1000, TackleCat: 1, PerFishLimit: 2, MaxFish: 2}, []string{"a", "b1", "b2"}},
		{"零不限", LeaderboardFilter{SinceTS: 1000, TackleCat: -1, MaxFish: 0}, all},
		{"负数不限", LeaderboardFilter{SinceTS: 1000, TackleCat: -1, MaxFish: -3}, all},
		{"上限超过实际鱼种数", LeaderboardFilter{TackleCat: 3, MaxFish: 10}, []string{"other"}},
		{"无匹配记录", LeaderboardFilter{TackleCat: 11, MaxFish: 60}, nil},
	})
}

func TestLeaderboardCatchesFilterAndRanking(t *testing.T) {
	rows := []rankingFixture{
		{"roach", "r1", 450, 1600, 3},
		{"roach", "r2", 350, 1700, 1},
		{"roach", "r3", 300, 1500, 1},
		{"roach", "r_old", 2000, 800, 3},
		{"bream", "later", 500, 1500, 1},
		{"bream", "z_first_id", 500, 1200, 1},
		{"bream", "a_second_id", 500, 1200, 1},
		{"bream", "heavier", 600, 1400, 1},
		{"bream", "light", 400, 1300, 1},
		{"bream", "other", 800, 1400, 3},
		{"bream", "old", 1200, 900, 1},
	}
	checkLeaderboard(t, rows, []rankingCase{
		{"重量降序，同重按时间和ID升序", LeaderboardFilter{SinceTS: 1200, TackleCat: 1, PerFishLimit: 3, MaxFish: 2}, []string{"heavier", "z_first_id", "a_second_id", "r2", "r3"}},
		{"默认每种三条", LeaderboardFilter{SinceTS: 1000, TackleCat: -1}, []string{"other", "heavier", "z_first_id", "r1", "r2", "r3"}},
		{"不限时间和钓法", LeaderboardFilter{TackleCat: -1, PerFishLimit: 10}, []string{"old", "other", "heavier", "z_first_id", "a_second_id", "later", "light", "r_old", "r1", "r2", "r3"}},
		{"只取指定钓法", LeaderboardFilter{SinceTS: 1000, TackleCat: 3, PerFishLimit: 2}, []string{"other", "r1"}},
	})
}
