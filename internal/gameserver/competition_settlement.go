package gameserver

import (
	"context"
	"time"

	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func (s *Server) settleCompetition(ctx context.Context, id string, now float64) (*store.Competition, bool, error) {
	changed, err := s.DB.SettleCompetition(ctx, id, now, careerCounterResultsDonePrefix+id, careerCounterWins, snapshotCompetition)
	if err != nil {
		return nil, false, err
	}
	c, err := s.DB.GetCompetition(ctx, id)
	return c, changed, err
}

func (s *Server) pushCompetitionSettlement(c *store.Competition) {
	body := proto.Args524(buildCompetitionObject(c))
	for _, m := range c.Members {
		for _, sess := range s.sessionsForUID(m.UID) {
			sess.Push(6, 16, body)
			sess.Push2_1()
		}
	}
}

func (s *Server) runCompetitionSettlement(done <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)
	if s.DB == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-ticker.C:
			s.settleDueCompetitions(done, float64(now.UnixNano())/1e9)
		}
	}
}

func (s *Server) settleDueCompetitions(done <-chan struct{}, now float64) {
	ctx, cancel := newDBContext()
	state := int64(store.CompetitionRunning)
	rooms, err := s.DB.ListCompetitions(ctx, &state)
	cancel()
	if err != nil {
		s.log.Warn("扫描到期比赛失败", "err", err)
		return
	}
	for _, room := range rooms {
		select {
		case <-done:
			return
		default:
		}
		if room.StartedTS <= 0 || room.StartedTS+float64(room.DurationSec) > now {
			continue
		}
		ctx, cancel := newDBContext()
		c, changed, err := s.settleCompetition(ctx, room.ID, now)
		cancel()
		if err != nil {
			s.log.Warn("到期比赛结算失败", "comp", room.ID, "err", err)
			continue
		}
		if changed {
			s.pushCompetitionSettlement(c)
		}
	}
}
