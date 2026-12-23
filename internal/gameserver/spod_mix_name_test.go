package gameserver

import (
	"testing"

	"rf4server/internal/proto"
)

func TestSpodMixNameSwitch(t *testing.T) {
	s, db := newRigTestServer(t)
	ctx := t.Context()
	const uid = int64(1000001)
	rod, err := s.CreateItem(ctx, uid, "spod_10132_3_5LB", "backpack", 1)
	if err != nil || !s.rigSetType(ctx, uid, rod.GUID, rigTypeSpod) {
		t.Fatalf("create spod rod: %v", err)
	}
	check := func(v *proto.Value, name, prefix string, qty int64) {
		t.Helper()
		if v == nil || v.TypeID != 120 {
			t.Fatal("missing feed mix in item snapshot")
		}
		if v.Fields[8].StrOr() != name || v.Fields[9].StrOr() != prefix ||
			int64(v.Fields[10].U32()) != qty || int64(v.Fields[22].U32()) != qty {
			t.Fatalf("want name=%q prefix=%q qty=%d, got %q %q %d/%d", name, prefix, qty,
				v.Fields[8].StrOr(), v.Fields[9].StrOr(), v.Fields[10].U32(), v.Fields[22].U32())
		}
	}
	var firstStack string
	for _, tc := range []struct {
		name, prefix, want string
		qty                int64
	}{
		{"帝王蟹", "", "帝王蟹", 60},
		{"椰子奶油", "", "椰子奶油", 60},
		{"最后一份", "", "最后一份", 1},
		{"", "", "", 1},
		{"自制", "原前缀", "原前缀", 1},
	} {
		row := feedTestSeed(t, s, uid, "feed_dry", tc.qty, []string{"mix_combi"})
		if err := setItemName(row, tc.name); err != nil {
			t.Fatal(err)
		}
		if tc.prefix != "" {
			fields, err := FieldsFromJSON(row.FieldsJSON)
			if err != nil {
				t.Fatal(err)
			}
			fields[9].Str = &tc.prefix
			row.FieldsJSON, err = FieldsToJSON(fields)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := db.UpdateItemFields(ctx, row.GUID, row.FieldsJSON, row.Qty, row.Durability, row.Workmanship, row.RigGUID); err != nil {
			t.Fatal(err)
		}
		if firstStack == "" {
			firstStack = row.GUID
		}
		res := s.rigSetComponent(ctx, uid, rod.GUID, 0, row.GUID, 225,
			rigSetOpts{ParentType: familyRod, EnforceCategory: true, SplitStack: true})
		if res.Err != nil || res.MountedGUID == "" {
			t.Fatalf("mount %q: %+v", tc.name, res)
		}
		body, err := proto.EncodeValue(buildRigSnapshot800(res.AddedTrees, res.UpdatedTrees, res.RemovedGUIDs), s.Table())
		if err != nil {
			t.Fatal(err)
		}
		snap, n, err := proto.DecodeValue(body, 0, s.Table())
		if err != nil || n != len(body) || snap.TypeID != 800 {
			t.Fatalf("decode snapshot: %v", err)
		}
		var mounted *proto.Value
		for _, f := range snap.Fields[:2] {
			for _, v := range f.Val.Items {
				if v.TypeID != 120 {
					continue
				}
				if v.Fields[11].Hex == res.MountedGUID {
					mounted = v
				} else if v.Fields[9].StrOr() != "" {
					t.Fatalf("display prefix leaked into backpack: %q", v.Fields[9].StrOr())
				}
			}
		}
		check(mounted, tc.name, tc.want, 1)
		if tc.qty > 1 {
			check(res.SourceTree, tc.name, "", tc.qty-1)
		}
		saved := mustItem(t, db, res.MountedGUID)
		fields, err := FieldsFromJSON(saved.FieldsJSON)
		if err != nil || fields[9].StrOr() != tc.prefix {
			t.Fatalf("persisted prefix changed: %v", err)
		}
		reloaded, err := s.ItemToTree(ctx, saved)
		if err != nil {
			t.Fatal(err)
		}
		check(reloaded, tc.name, tc.want, 1)
	}
	// 上一份已退回原堆。换到普通底钓竿后不应带上打窝槽的临时前缀。
	stock := mustItem(t, db, firstStack)
	if stock.Qty != 60 || stock.Container != "backpack" {
		t.Fatalf("returned mix: qty=%d container=%s", stock.Qty, stock.Container)
	}
	other, err := s.mountStack(ctx, uid, baitTestRod(t, s), firstStack, catGroundbaitMix, 0, 1, splitOptions(false))
	if err != nil || len(other.AddedTrees) != 1 {
		t.Fatalf("mount on feeder: %v", err)
	}
	check(other.AddedTrees[0], "帝王蟹", "", 1)
}
