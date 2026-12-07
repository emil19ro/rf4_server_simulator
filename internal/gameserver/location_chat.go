package gameserver

import "rf4server/internal/proto"

type locationPush struct {
	level   string
	channel string
	sub     uint8
	body    *proto.Value
}

// Location broadcasts must not wait on another gateway's socket. One bounded
// FIFO per recipient keeps membership changes ordered and limits pending work.
func (s *Session) queueLocationPush(level, channel string, sub uint8, body *proto.Value) {
	if s.Closed() || s.tunnel == nil {
		return
	}
	s.locationPushOnce.Do(func() {
		s.locationPushes = make(chan locationPush, 64)
		go s.runLocationPushes()
	})
	select {
	case <-s.Done():
	case s.locationPushes <- locationPush{level: level, channel: channel, sub: sub, body: body}:
	default:
		// A client that cannot consume membership changes must reconnect and
		// fetch a complete list rather than silently retain an incomplete one.
		s.Close("location_push_queue_full")
	}
}

// runLocationPushes owns delivery order for this session. A membership delta
// and its cache refresh are delivered before consuming the next FIFO item.
func (s *Session) runLocationPushes() {
	for {
		select {
		case <-s.Done():
			return
		case push := <-s.locationPushes:
			if s.Closed() {
				return
			}
			if s.Srv.currentLevel(s.Userid) != push.level || sessChannel(s).Name != push.channel {
				continue
			}
			if !s.deliverLocationPush(push) {
				return
			}
		}
	}
}

func (s *Session) deliverLocationPush(push locationPush) bool {
	callID := s.Push(24, push.sub, push.body)
	if callID == 0 {
		s.Close("location_push_failed")
		return false
	}
	if push.sub != 28 && push.sub != 29 {
		return true
	}
	s.log.Debug("location_chat_membership_sent", "cmd", cmdKey(24, push.sub),
		"member_uid", push.body.ArgItem(0).Num, "level", push.level, "channel", push.channel, "call", callID)
	// Membership deltas update the recent-participant model. The public Players
	// tab needs 24/31 to reselect the channel via 24/2 and reload its 24/4 cache.
	if s.Push(24, 31, proto.Args524(proto.StrVal(push.channel))) == 0 {
		s.Close("location_refresh_failed")
		return false
	}
	s.log.Debug("location_chat_cache_refresh_sent", "channel", push.channel, "level", push.level)
	return true
}

// notifyLocationMember uses the client's 24/28 (join) and 24/29 (leave)
// handlers. Their arguments are UID, channel ID, in that order. Unlike
// 24/27, these handlers require an exact channel ID match.
func (s *Server) notifyLocationMember(uid int64, level, channel string, joined bool) {
	if uid <= 0 {
		return
	}
	peers := s.locationPeers(level, channel)
	connections := 0
	for _, peer := range peers {
		if peer.Userid == uid {
			connections++
		}
	}
	// Closing an old connection must not remove the replacement connection
	// from other clients' lists.
	if (joined && connections == 0) || (!joined && connections != 0) {
		s.log.Debug("location_chat_membership_skipped", "member_uid", uid, "level", level,
			"channel", channel, "joined", joined, "remaining_connections", connections)
		return
	}
	sub := uint8(29)
	if joined {
		sub = 28
	}
	recipients := 0
	for _, peer := range peers {
		if peer.Userid != uid {
			recipients++
			peer.queueLocationPush(level, channel, sub, proto.Args524(proto.U32(uint32(uid)), proto.StrVal(channel)))
		}
	}
	s.log.Debug("location_chat_membership_enqueued", "member_uid", uid, "level", level,
		"channel", channel, "cmd", cmdKey(24, sub), "recipient_count", recipients)
}

func (s *Server) joinLocationChannel(sess *Session, level, channel string) {
	connections := 0
	for _, peer := range s.locationPeers(level, channel) {
		if peer.Userid == sess.Userid {
			connections++
		}
	}
	if connections == 1 {
		s.notifyLocationMember(sess.Userid, level, channel, true)
	}
}

func (s *Server) moveLocationMember(uid int64, oldLevel, newLevel string) {
	channels := make(map[string]bool)
	s.mu.Lock()
	for _, peer := range s.sessions {
		if peer != nil && peer.Userid == uid && !peer.Closed() {
			channels[sessChannel(peer).Name] = true
		}
	}
	s.mu.Unlock()
	s.setLevel(uid, newLevel)
	if oldLevel != newLevel {
		for channel := range channels {
			s.notifyLocationMember(uid, oldLevel, channel, false)
			s.notifyLocationMember(uid, newLevel, channel, true)
		}
	}
}

func locationPlayerCount(peers []*Session) uint32 {
	seen := make(map[int64]bool, len(peers))
	for _, peer := range peers {
		seen[peer.Userid] = true
	}
	return uint32(len(seen))
}

// locationPeers snapshots live connections before resolving locations or sending.
func (s *Server) locationPeers(level, channel string) []*Session {
	s.mu.Lock()
	all := make([]*Session, 0, len(s.sessions))
	for _, peer := range s.sessions {
		all = append(all, peer)
	}
	s.mu.Unlock()
	peers := make([]*Session, 0, len(all))
	for _, peer := range all {
		if peer != nil && !peer.Closed() && peer.Userid > 0 && s.currentLevel(peer.Userid) == level && sessChannel(peer).Name == channel {
			peers = append(peers, peer)
		}
	}
	return peers
}
