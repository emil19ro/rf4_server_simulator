package gameserver

import (
	"encoding/json"
	"math"
	"strings"

	"rf4server/internal/proto"
	"rf4server/internal/store"
)

type competitionRules struct {
	WinCond  int64     `json:"win_cond"`
	Format   int64     `json:"format"`
	Region   string    `json:"region"`
	EntryFee int64     `json:"entry_fee"`
	Currency int64     `json:"currency"`
	MinLevel int64     `json:"min_level"`
	MaxLevel int64     `json:"max_level"`
	RigClass int64     `json:"rig_class"`
	RigType  int64     `json:"rig_type"`
	RodType  int64     `json:"rod_type"`
	RodPower int64     `json:"rod_power"`
	FishKeys []string  `json:"fish_keys,omitempty"`
	FishKey  string    `json:"fish_key,omitempty"`
	Options  [5]uint32 `json:"options"`
}

func readCompetitionRules(c *store.Competition) competitionRules {
	r := competitionRules{WinCond: 2, MinLevel: 1, MaxLevel: 80, Region: "CN"}
	_ = json.Unmarshal([]byte(c.CondJSON), &r)
	if !validCompetitionWinCond(r.WinCond) {
		r.WinCond = 2
	}
	if len(r.FishKeys) == 0 && r.FishKey != "" {
		r.FishKeys = []string{r.FishKey}
	}
	return r
}

// 创建和编辑只接受客户端可设置的字段，名单、奖池、开始时间均由服务端计算。
func competitionSettings(ctx *Ctx) (string, store.CompetitionPatch, bool) {
	var patch store.CompetitionPatch
	var id string
	if obj := findObj(ctx.Tree, "idmlhhjaepi"); obj != nil {
		if obj.FieldCount() != 31 {
			return "", patch, false
		}
		f := obj.Fields
		id = f[0].StrOr()
		patch.Name = f[2].Str
		limit := int64(f[7].U32())
		patch.MaxMembers = &limit
		patch.MapKey = f[8].Str
		switch preset := f[6].Byte(); preset {
		case 1, 2, 4:
			duration := int64(preset) * 1800
			patch.DurationSec = &duration
		case 0:
		default:
			return "", patch, false
		}
		if f[10].U64() > math.MaxInt64 || f[11].U32() > 1 {
			return "", patch, false
		}
		r := competitionRules{
			Format: int64(f[5].Byte()), EntryFee: int64(f[10].U64()), Currency: int64(f[11].U32()),
			MinLevel: int64(f[13].U32()), MaxLevel: int64(f[14].U32()),
			RigClass: int64(f[16].Byte()), RigType: int64(f[18].Byte()), RodType: int64(f[20].Byte()),
			WinCond: int64(f[21].Byte()), RodPower: int64(f[30].Byte()), Region: strings.ToUpper(strings.TrimSpace(f[26].StrOr())),
			Options: [5]uint32{f[9].U32(), f[15].U32(), f[17].U32(), f[19].U32(), f[29].U32()},
		}
		if r.MinLevel == 0 {
			r.MinLevel = 1
		}
		if r.MaxLevel == 0 {
			r.MaxLevel = 80
		}
		if r.WinCond == 0 {
			r.WinCond = 2
		}
		if r.Region == "" && r.Currency == 0 {
			r.Region = "CN"
		}
		if !validCompetitionWinCond(r.WinCond) || r.MinLevel > r.MaxLevel || r.Format > 4 ||
			(r.Currency == 1 && (r.Region == "" || r.Region == "GL")) {
			return "", patch, false
		}
		if fish := f[22].Val; fish != nil && !fish.IsKind(proto.KindNull) {
			if !fish.IsKind(proto.KindArgs) || fish.ArgCodeStr() != "1" {
				return "", patch, false
			}
			for _, v := range fish.Items {
				key := strings.TrimSpace(v.StrOr())
				if key == "" {
					return "", patch, false
				}
				r.FishKeys = append(r.FishKeys, key)
			}
		}
		raw, _ := json.Marshal(r)
		cond := string(raw)
		patch.CondJSON = &cond
		return id, patch, true
	}
	// 兼容早期平铺请求，不能把畸形对象当作平铺参数。
	if ctx.Tree.ArgItem(0).IsKind(proto.KindObj) {
		return "", patch, false
	}
	strs := deepStrings(ctx.Tree)
	if ctx.Sub == 5 && len(strs) > 0 {
		id, strs = strs[0], strs[1:]
	}
	if len(strs) > 0 {
		patch.Name = &strs[0]
	}
	if len(strs) > 1 {
		patch.MapKey = &strs[1]
	}
	if ints := deepInts(ctx.Tree); len(ints) > 0 {
		if ints[0] >= 0 {
			patch.MaxMembers = &ints[0]
		}
		for _, v := range ints[1:] {
			if validCompetitionWinCond(v) {
				raw, _ := json.Marshal(map[string]int64{"win_cond": v})
				cond := string(raw)
				patch.CondJSON = &cond
				break
			}
		}
	}
	return id, patch, true
}
