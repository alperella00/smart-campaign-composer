package api

import (
	"context"
	"log/slog"

	"smart-campaign-composer/internal/audience"
	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/llm"
)

type createRequest struct {
	Brief string `json:"brief"`
}

type briefRequest struct {
	Version int    `json:"version"` // pazarlamacının gördüğü sürüm
	Brief   string `json:"brief"`
}

// briefReply, kaydedilen kampanya ve seçilen kitledir.
type briefReply struct {
	campaign.Edited
	Reach    audience.Reach              `json:"reach"`
	Previews map[string]campaign.Preview `json:"previews"`
}

func (s *Server) create(ctx context.Context, _ int64, r createRequest) (any, error) {
	if err := campaign.CheckBrief(r.Brief); err != nil {
		return nil, err
	}
	return s.saveAudience(ctx, r.Brief, func(rule audience.Rule) (campaign.Campaign, error) {
		return campaign.Create(ctx, s.DB, r.Brief, rule, s.LLM.Name())
	})
}

// changeBrief kilidi Claude'a sormadan önce alır; eski sekmeden veya üretim sürerken gelen
// istek Claude'a hiç gitmez.
func (s *Server) changeBrief(ctx context.Context, id int64, r briefRequest) (any, error) {
	if err := campaign.CheckBrief(r.Brief); err != nil {
		return nil, err
	}
	g, err := campaign.StartGeneration(ctx, s.DB, id, r.Version)
	if err != nil {
		return nil, err
	}
	defer release(ctx, g)
	return s.saveAudience(ctx, r.Brief, func(rule audience.Rule) (campaign.Campaign, error) {
		return g.SaveBrief(ctx, r.Brief, rule, s.LLM.Name())
	})
}

// release her çıkışta çalışır, panic'te bile. Kayıt kilidi zaten açtıysa etkisizdir.
func release(ctx context.Context, g campaign.Generation) {
	if err := g.Release(ctx); err != nil {
		slog.Error("üretim kilidi açılamadı, 2 dakika içinde kendiliğinden açılır", "kampanya", g.Campaign.ID, "hata", err)
	}
}

// saveAudience brief'in kuralını çıkarır, kişileri sayar ve en son kaydeder. Daha önceki
// her hata kayıtlı kampanyayı olduğu gibi bırakır.
func (s *Server) saveAudience(ctx context.Context, brief string, save func(audience.Rule) (campaign.Campaign, error)) (any, error) {
	found, err := s.LLM.Audience(ctx, brief)
	if err != nil {
		return nil, err
	}
	if found.Question != "" {
		return nil, &campaign.Rejection{Code: campaign.NeedsClarification, Message: found.Question}
	}
	now, err := s.Now(ctx)
	if err != nil {
		return nil, err
	}
	reach, err := audience.Count(ctx, s.DB, found.Rule, now)
	if err != nil {
		return nil, err
	}
	previews, err := campaign.Previews(ctx, s.DB, found.Rule, now)
	if err != nil {
		return nil, err
	}
	saved, err := save(found.Rule)
	if err != nil {
		return nil, err
	}
	return briefReply{Edited: saved.Checked(), Reach: reach, Previews: previews}, nil
}

// briefAdvice. Invalid'in ayrıntısı Claude'a yazılmıştır, pazarlamacıya bir şey söylemez.
var briefAdvice = map[llm.Problem]string{
	llm.Refused: "Claude bu isteği yanıtlamadı. Brief'i değiştirip tekrar deneyin",
	llm.Invalid: "Claude bu brief'ten geçerli bir kitle çıkaramadı. Brief'i netleştirip tekrar deneyin",
}
