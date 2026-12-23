package gameserver

import (
	"context"

	"rf4server/internal/proto"
)

// ---- 装配快照 ----

// buildRigSnapshot800 由三段素材构造 800 容器快照：
// f0 是新增物品，f1 是更新物品，f2 是移除的 GUID；空段为 null。
func buildRigSnapshot800(added []*proto.Value, updated []*proto.Value, removed []string) *proto.Value {
	f0 := proto.Null()
	if len(added) > 0 {
		f0 = proto.Args(proto.S("61"), added...)
	}
	f1 := proto.Null()
	if len(updated) > 0 {
		f1 = proto.Args(proto.S("61"), updated...)
	}
	f2 := proto.Null()
	if len(removed) > 0 {
		f2 = proto.GuidArr(removed)
	}
	return build800(f0, f1, f2)
}

// buildRigSnapshotForParent 根据数据库中的装备状态构造快照：
// 竿进入 f1，物品进入 f0，移除的 GUID 进入 f2。
// released 可选（variadic 保持旧调用点兼容）：去重退回背包物品的树并入 f1，
// 让客户端立即看到组件回到背包，避免残留"已挂载"显示。
func (s *Server) buildRigSnapshotForParent(ctx context.Context, parentGUID, itemGUID, removedGUID string, released ...[]*rigReleased) *proto.Value {
	var added []*proto.Value
	var updated []*proto.Value
	var removed []string
	if parentGUID != "" {
		if row, err := s.DB.GetItemByGUID(ctx, parentGUID); err == nil && row != nil {
			if t, terr := s.itemTree(ctx, row); terr == nil {
				updated = append(updated, t)
			}
		}
	}
	if itemGUID != "" {
		if row, err := s.DB.GetItemByGUID(ctx, itemGUID); err == nil && row != nil {
			if t, terr := s.itemTree(ctx, row); terr == nil {
				added = append(added, t)
			}
		}
	}
	if removedGUID != "" {
		removed = append(removed, removedGUID)
	}
	for _, group := range released {
		updated = append(updated, releasedReturnTrees(group)...)
		for _, rel := range group {
			if rel != nil && !rel.Returned {
				removed = append(removed, rel.GUID)
			}
		}
	}
	return buildRigSnapshot800(added, updated, removed)
}

// queueSourceStackRefresh 在响应写回后强制刷新来源堆的客户端计数。
// 客户端只对「移除 + 新增」更新背包数量，同 guid 的数量更新会被忽略；
// 因此退回拆分子实例后要先 4/21 移除旧栈，再用 4/22 重新加入新数量的树。
func (s *Server) queueSourceStackRefresh(ctx *Ctx, results ...*rigDetachResult) {
	if ctx == nil {
		return
	}
	var guids []string
	var trees []*proto.Value
	seen := map[string]bool{}
	for _, res := range results {
		if res == nil || res.SourceGUID == "" || res.SourceTree == nil || seen[res.SourceGUID] {
			continue
		}
		seen[res.SourceGUID] = true
		guids = append(guids, res.SourceGUID)
		trees = append(trees, res.SourceTree)
	}
	if len(guids) == 0 {
		return
	}
	s.queueStackRefresh(ctx, guids, trees)
}

// queueStackRefresh 在回包后「先移除再重新加入」背包栈，强制客户端采用新数量。
func (s *Server) queueStackRefresh(ctx *Ctx, guids []string, trees []*proto.Value) {
	if ctx == nil || len(guids) == 0 || len(trees) == 0 {
		return
	}
	sess := ctx.Sess
	ctx.AfterResponse(func() {
		sess.Push4_21(guids)
		sess.Push(4, 22, proto.Args(proto.S("61"), trees...))
	})
}

// queueSplitSourceRefresh 在回包后刷新拆分挂载的来源堆计数。
func (s *Server) queueSplitSourceRefresh(ctx *Ctx, res *rigSetResult) {
	if res == nil || res.SourceGUID == "" || res.SourceTree == nil {
		return
	}
	s.queueStackRefresh(ctx, []string{res.SourceGUID}, []*proto.Value{res.SourceTree})
}

// buildDetachSnapshot 构造单件拆卸的响应快照：
// f1 包含退回树和竿，f2 包含整条删除的子实例 GUID。
func (s *Server) buildDetachSnapshot(ctx context.Context, parentGUID string, res *rigDetachResult) *proto.Value {
	var updated []*proto.Value
	updated = append(updated, res.trees()...)
	if parentGUID != "" {
		if row, err := s.DB.GetItemByGUID(ctx, parentGUID); err == nil && row != nil {
			if t, terr := s.itemTree(ctx, row); terr == nil {
				updated = append(updated, t)
			}
		}
	}
	return buildRigSnapshot800(nil, updated, res.removedGUIDs())
}

// buildDetachSnapshotAll 构造全部拆卸的响应快照：f1 包含全部退回树和竿。
func (s *Server) buildDetachSnapshotAll(ctx context.Context, parentGUID string, results []*rigDetachResult) *proto.Value {
	var updated []*proto.Value
	var removed []string
	for _, r := range results {
		updated = append(updated, r.trees()...)
		removed = append(removed, r.removedGUIDs()...)
	}
	if parentGUID != "" {
		if row, err := s.DB.GetItemByGUID(ctx, parentGUID); err == nil && row != nil {
			if t, terr := s.itemTree(ctx, row); terr == nil {
				updated = append(updated, t)
			}
		}
	}
	return buildRigSnapshot800(nil, updated, removed)
}

// buildRigSnapshotFull 构造 15/x、16/x、13/x 返回的全量快照。
func (s *Server) buildRigSnapshotFull(ctx context.Context, uid int64, detached ...*rigDetachResult) *proto.Value {
	out, _ := s.loadContainerItemTrees(ctx, uid, []string{"backpack", "rig"}, s.itemTree)
	// 合堆后旧装填物已不在全量列表里，客户端仍需明确移除它。
	var removed []string
	for _, r := range detached {
		removed = append(removed, r.removedGUIDs()...)
	}
	if len(removed) > 0 {
		return build800(out, proto.Args(proto.S("61")), proto.GuidArr(removed))
	}
	return build800(out, proto.Null(), proto.Null())
}
