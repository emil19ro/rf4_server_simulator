package gameserver

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"time"

	"rf4server/internal/proto"
	"rf4server/internal/store"
	"rf4server/internal/wiregen"
)

type competitionStanding struct {
	UID, Score, BestWeight, BestGrade, Prize int64
	Catches                                  []store.CompetitionCatch
}

func competitionScore(cond int64, catches []store.CompetitionCatch) int64 {
	if len(catches) == 0 {
		return 0
	}
	type group struct {
		key   string
		total int64
		count int64
		min   int64
	}
	groupsByKey := make(map[string]*group)
	minAny := catches[0].WeightG
	var maxWeight int64
	for _, c := range catches {
		if c.WeightG > maxWeight {
			maxWeight = c.WeightG
		}
		if c.WeightG < minAny {
			minAny = c.WeightG
		}
		g := groupsByKey[c.FishKey]
		if g == nil {
			g = &group{key: c.FishKey, min: c.WeightG}
			groupsByKey[c.FishKey] = g
		}
		g.total += c.WeightG
		g.count++
		if c.WeightG < g.min {
			g.min = c.WeightG
		}
	}
	groups := make([]*group, 0, len(groupsByKey))
	for _, g := range groupsByKey {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].total != groups[j].total {
			return groups[i].total > groups[j].total
		}
		return groups[i].key < groups[j].key
	})
	sumTop := func(n int) int64 {
		var total int64
		for i := 0; i < len(groups) && i < n; i++ {
			total += groups[i].total
		}
		return total
	}
	switch cond {
	case 1, 7:
		return sumTop(1)
	case 2:
		return maxWeight
	case 3:
		return sumTop(3)
	case 4:
		var best int64
		for _, g := range groups {
			if g.count > best {
				best = g.count
			}
		}
		return best
	case 5:
		return int64(len(catches))
	case 6:
		return int64(len(groups))
	case 8:
		var total int64
		for _, c := range catches {
			total += c.WeightG
		}
		return total
	case 9:
		return sumTop(2)
	case 10:
		var dominant *group
		for _, g := range groups {
			if dominant == nil || g.count > dominant.count ||
				(g.count == dominant.count && g.key < dominant.key) {
				dominant = g
			}
		}
		if dominant != nil {
			return dominant.min
		}
	case 11:
		return minAny
	}
	return maxWeight
}

func rankCompetition(cond int64, standings []competitionStanding) {
	ascending := cond == 10 || cond == 11
	sort.SliceStable(standings, func(i, j int) bool {
		a, b := standings[i], standings[j]
		if a.Score == 0 && b.Score != 0 {
			return false
		}
		if b.Score == 0 && a.Score != 0 {
			return true
		}
		if a.Score != b.Score {
			if ascending {
				return a.Score < b.Score
			}
			return a.Score > b.Score
		}
		return a.UID < b.UID
	})
}

func competitionRigClass(cat int64) int64 {
	if cat == 11 {
		return 5
	}
	return cat
}

func (r competitionRules) matches(c store.CompetitionCatch, level string) bool {
	return (level == "" || c.LocLevel == level) &&
		(len(r.FishKeys) == 0 || slices.Contains(r.FishKeys, c.FishKey)) &&
		(r.RigClass == 0 || r.RigClass == competitionRigClass(c.TackleCat)) &&
		(r.RigType == 0 || r.RigType == c.RigType) &&
		(r.RodType == 0 || r.RodType == c.RodType) &&
		(r.RodPower == 0 || r.RodPower == c.RodPower)
}

func competitionStandings(c *store.Competition, byUID map[int64][]store.CompetitionCatch) []competitionStanding {
	rules := readCompetitionRules(c)
	out := make([]competitionStanding, 0, len(c.Members))
	for _, m := range c.Members {
		st := competitionStanding{UID: m.UID, BestGrade: 1}
		for _, r := range byUID[m.UID] {
			if !rules.matches(r, c.MapKey) {
				continue
			}
			st.Catches = append(st.Catches, r)
			if r.WeightG > st.BestWeight {
				st.BestWeight, st.BestGrade = r.WeightG, r.Grade
			}
		}
		st.Score = competitionScore(rules.WinCond, st.Catches)
		out = append(out, st)
	}
	rankCompetition(rules.WinCond, out)
	return out
}

func snapshotCompetition(c *store.Competition, byUID map[int64][]store.CompetitionCatch) ([]store.CompetitionResult, error) {
	standings := competitionStandings(c, byUID)
	rows := make([]store.CompetitionResult, 0, len(standings))
	for i, st := range standings {
		raw, err := json.Marshal(st.Catches)
		if err != nil {
			return nil, err
		}
		rows = append(rows, store.CompetitionResult{CompID: c.ID, UID: st.UID, Rank: int64(i + 1), Score: st.Score, WeightG: st.BestWeight, Grade: st.BestGrade, CatchesJSON: string(raw)})
	}
	return rows, nil
}

func (s *Server) buildCompetitionStandings(ctx context.Context, c *store.Competition) ([]competitionStanding, error) {
	if c.State == store.CompetitionFinished {
		rows, err := s.DB.ListCompetitionResults(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		out := make([]competitionStanding, 0, len(rows))
		for _, r := range rows {
			st := competitionStanding{UID: r.UID, Score: r.Score, BestWeight: r.WeightG, BestGrade: r.Grade, Prize: r.Prize}
			if err := json.Unmarshal([]byte(r.CatchesJSON), &st.Catches); err != nil {
				return nil, err
			}
			out = append(out, st)
		}
		return out, nil
	}
	if c.State != store.CompetitionRunning || c.StartedTS <= 0 {
		return competitionStandings(c, nil), nil
	}
	// 当前时钟刻度内已提交的鱼也要可见，正式截止点仍为开区间。
	now := float64(time.Now().UnixNano()) / 1e9
	until := min(math.Nextafter(now, math.Inf(1)), c.StartedTS+float64(c.DurationSec))
	rows, err := s.DB.CompetitionCatchRecords(ctx, c, until)
	if err != nil {
		return nil, err
	}
	return competitionStandings(c, rows), nil
}

func buildCompetitionResultsObject(state int64, standings []competitionStanding) *proto.Value {
	entries := make([]*proto.Value, 0, len(standings))
	for i, st := range standings {
		var winner uint32
		if state == store.CompetitionFinished && i == 0 && st.Score > 0 {
			winner = 1
		}
		fish := make([]*proto.Value, 0, len(st.Catches))
		for _, r := range st.Catches {
			fish = append(fish, wiregen.MustMakeObj("pdoehjijlah", map[int]*proto.Value{
				0: proto.StrVal(r.FishKey), 1: proto.U32(uint32(st.UID)), 3: proto.U32(uint32(r.Grade)),
				4: proto.F32(float32(r.WeightG) / 1000), 6: proto.StrVal(r.LocLevel), 7: proto.U32(0),
				8: proto.U32(uint32(competitionRigClass(r.TackleCat))), 9: proto.U32(uint32(r.RodType)), 10: proto.U32(uint32(r.RigType)),
			}))
		}
		details := wiregen.MustMakeObj("fnjglfejkeg", map[int]*proto.Value{0: proto.Args(proto.S("9"), fish...), 1: proto.U32(clampU32(st.Score))})
		entries = append(entries, wiregen.MustMakeObj("dfilcinmdha", map[int]*proto.Value{
			0: proto.U32(uint32(i + 1)), 1: proto.U32(winner), 2: proto.U64(uint64(st.Prize)), 3: proto.U32(0),
			4: details, 5: proto.U32(uint32(st.UID)), 6: proto.U32(winner), 7: proto.U32(2),
		}))
	}
	return wiregen.MustMakeObj("kabpkpdlcbc", map[int]*proto.Value{
		0: proto.Args(proto.S("8"), entries...), 1: proto.U32(0), 2: proto.Null(), 3: proto.Null(),
	})
}

func hCompetitionResults(ctx *Ctx) ([]byte, bool) {
	empty := func() ([]byte, bool) { return encodeCompetitionValue(ctx, buildCompetitionResultsObject(0, nil)) }
	db := competitionDB(ctx)
	if db == nil {
		return empty()
	}
	dbCtx, cancel := newDBContext()
	defer cancel()
	c, err := db.CompetitionForUser(dbCtx, ctx.Sess.Userid)
	if err != nil || c == nil {
		return empty()
	}
	s := ctx.Sess.Srv
	if c.State == store.CompetitionRunning {
		now := float64(time.Now().UnixNano()) / 1e9
		if now >= c.StartedTS+float64(c.DurationSec) {
			finished, changed, err := s.settleCompetition(dbCtx, c.ID, now)
			if err != nil {
				ctx.Log.Error("比赛结算失败", "comp", c.ID, "err", err)
				return empty()
			}
			c = finished
			if changed {
				afterCompetitionResponse(ctx, func() { s.pushCompetitionSettlement(c) })
			}
		}
	}
	standings, err := s.buildCompetitionStandings(dbCtx, c)
	if err != nil {
		ctx.Log.Error("6/3 读取比赛成绩失败", "err", err)
		return empty()
	}
	return encodeCompetitionValue(ctx, buildCompetitionResultsObject(c.State, standings))
}
