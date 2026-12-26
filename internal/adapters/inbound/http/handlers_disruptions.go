package http

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/node-topology/internal/adapters/inbound/http/page"
	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/application/views"
	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
)

type disruptionScopeBody struct {
	NodeIDs   []node.ID   `json:"nodeIds"`
	LaneIDs   []lane.ID   `json:"laneIds"`
	RegionIDs []region.ID `json:"regionIds"`
}

// forecastBody is what a declaration and a revision share.
type forecastBody struct {
	Scope                disruptionScopeBody `json:"scope"`
	StartsAt             time.Time           `json:"startsAt"`
	EndsAt               time.Time           `json:"endsAt"`
	ExpectedDelayMinutes int                 `json:"expectedDelayMinutes"`
}

func (b forecastBody) forecast() disruption.Forecast {
	return disruption.Forecast{
		Scope:    disruption.Scope{NodeIDs: b.Scope.NodeIDs, LaneIDs: b.Scope.LaneIDs, RegionIDs: b.Scope.RegionIDs},
		StartsAt: b.StartsAt, EndsAt: b.EndsAt, ExpectedDelayMinutes: b.ExpectedDelayMinutes,
	}
}

type declareDisruptionBody struct {
	Kind disruption.Kind `json:"kind"`
	Note string          `json:"note"`
	forecastBody
}

type reviseDisruptionBody struct {
	Revision int `json:"revision"`
	forecastBody
}

func (s *Server) mountDisruptions(r chi.Router) {
	s.keyed(r, http.MethodPost, "/disruptions", s.declareDisruption)
	r.Get("/disruptions", s.listDisruptions)
	r.Get("/disruptions/{disruptionId}", s.getDisruption)
	s.keyed(r, http.MethodPost, "/disruptions/{disruptionId}/revisions", s.reviseDisruption)
	s.keyed(r, http.MethodPost, "/disruptions/{disruptionId}/endings", s.endDisruption)
}

func disruptionID(r *http.Request) disruption.ID {
	return disruption.ID(chi.URLParam(r, "disruptionId"))
}

// declareDisruption is POST /disruptions.
func (s *Server) declareDisruption(w http.ResponseWriter, r *http.Request) {
	var body declareDisruptionBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	d, err := s.Disruptions.DeclareDisruption.Execute(r.Context(), usecases.DeclareDisruptionCommand{
		Kind: body.Kind, Note: body.Note, Forecast: body.forecast(),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// reviseDisruption is POST /disruptions/{disruptionId}/revisions.
func (s *Server) reviseDisruption(w http.ResponseWriter, r *http.Request) {
	var body reviseDisruptionBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	d, err := s.Disruptions.ReviseDisruption.Execute(r.Context(), usecases.ReviseDisruptionCommand{
		DisruptionID: disruptionID(r), Revision: body.Revision, Forecast: body.forecast(),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// endDisruption is POST /disruptions/{disruptionId}/endings.
func (s *Server) endDisruption(w http.ResponseWriter, r *http.Request) {
	d, err := s.Disruptions.EndDisruption.Execute(r.Context(), disruptionID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// getDisruption is GET /disruptions/{disruptionId}.
func (s *Server) getDisruption(w http.ResponseWriter, r *http.Request) {
	d, err := s.Disruptions.GetDisruption.Execute(r.Context(), disruptionID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// listDisruptions is GET /disruptions?limit=&cursor=.
func (s *Server) listDisruptions(w http.ResponseWriter, r *http.Request) {
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	ds, err := s.Disruptions.ListDisruptions.Execute(r.Context(), usecases.ListDisruptionsQuery{AfterID: after, Limit: page.FetchSize(limit)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page.Of(ds, limit, func(d views.Disruption) page.Position { return idPosition(d.DisruptionID) }))
}
