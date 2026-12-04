package http

import (
	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/servicearea"
)

// Request bodies, exactly the schemas of apis/openapi.yaml. The decoder is
// strict: an unknown field is 400 malformed-request-body, a missing required
// field reaches the domain and is 422 validation-failed.

type vendorRefBody struct {
	VendorID       string `json:"vendorId"`
	VendorNodeCode string `json:"vendorNodeCode"`
}

type locationBody struct {
	PostalCode  string   `json:"postalCode"`
	CountryCode string   `json:"countryCode"`
	Lat         *float64 `json:"lat"`
	Lon         *float64 `json:"lon"`
}

type registerNodeBody struct {
	NodeType             string         `json:"nodeType"`
	Subtype              string         `json:"subtype"`
	Operator             string         `json:"operator"`
	VendorRef            *vendorRefBody `json:"vendorRef"`
	ServingStationNodeID string         `json:"servingStationNodeId"`
	RegionID             string         `json:"regionId"`
	Timezone             string         `json:"timezone"`
	Location             locationBody   `json:"location"`
}

func (b registerNodeBody) command() usecases.RegisterNodeCommand {
	cmd := usecases.RegisterNodeCommand{
		Type: node.Type(b.NodeType), Subtype: node.Subtype(b.Subtype), Operator: node.Operator(b.Operator),
		ServingStationNodeID: b.ServingStationNodeID,
		RegionID:             region.ID(b.RegionID), Timezone: b.Timezone,
		Location: node.GeoLocation{PostalCode: b.Location.PostalCode, CountryCode: b.Location.CountryCode, Lat: b.Location.Lat, Lon: b.Location.Lon},
	}
	if b.VendorRef != nil {
		cmd.Vendor = &node.VendorRef{VendorID: b.VendorRef.VendorID, VendorNodeCode: b.VendorRef.VendorNodeCode}
	}
	return cmd
}

type dayHoursBody struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type cutoffBody struct {
	LocalTime string   `json:"localTime"`
	Days      []string `json:"days"`
	MaxOrders int      `json:"maxOrders"`
}

type throughputBody struct {
	Value    int    `json:"value"`
	TimeUnit string `json:"timeUnit"`
	Unit     string `json:"unit"`
}

// cartonDimsBody: a missing edge decodes to 0, which the domain refuses, so
// the three edges are declared together or not at all.
type cartonDimsBody struct {
	L int `json:"l"`
	W int `json:"w"`
	H int `json:"h"`
}

type inboundBody struct {
	MaxCartonWeightG *int            `json:"maxCartonWeightG"`
	MaxCartonDimsMm  *cartonDimsBody `json:"maxCartonDimsMm"`
	AcceptsPallets   *bool           `json:"acceptsPallets"`
	RequiresSscc     *bool           `json:"requiresSscc"`
	MonthlyVolumeDm3 *int            `json:"monthlyVolumeDm3"`
}

func (b *inboundBody) limits() *node.InboundLimits {
	if b == nil {
		return nil
	}
	l := &node.InboundLimits{MaxCartonWeightG: b.MaxCartonWeightG, AcceptsPallets: b.AcceptsPallets, RequiresSscc: b.RequiresSscc, MonthlyVolumeDm3: b.MonthlyVolumeDm3}
	if d := b.MaxCartonDimsMm; d != nil {
		l.MaxCartonDimsMm = &node.CartonDims{L: d.L, W: d.W, H: d.H}
	}
	return l
}

type profileBody struct {
	ProfileRevision         int                     `json:"profileRevision"`
	Timezone                string                  `json:"timezone"`
	OperatingHoursByDay     map[string]dayHoursBody `json:"operatingHoursByDay"`
	Holidays                []string                `json:"holidays"`
	HandlingTimeMinutes     int                     `json:"handlingTimeMinutes"`
	Cutoffs                 []cutoffBody            `json:"cutoffs"`
	ThroughputCap           throughputBody          `json:"throughputCap"`
	SortDwellMinutes        *int                    `json:"sortDwellMinutes"`
	Inbound                 *inboundBody            `json:"inbound"`
	FastAssortmentVolumeDm3 *int                    `json:"fastAssortmentVolumeDm3"`
	DeclaredBy              string                  `json:"declaredBy"`
}

func (b profileBody) declaration() node.ProfileDeclaration {
	hours := make(node.OperatingHours, len(b.OperatingHoursByDay))
	for day, h := range b.OperatingHoursByDay {
		hours[node.Weekday(day)] = node.DayHours{Start: node.TimeOfDay(h.Start), End: node.TimeOfDay(h.End)}
	}
	cutoffs := make([]node.CutoffSlot, len(b.Cutoffs))
	for i, c := range b.Cutoffs {
		cutoffs[i] = node.CutoffSlot{LocalTime: node.TimeOfDay(c.LocalTime), MaxOrders: c.MaxOrders}
		for _, d := range c.Days {
			cutoffs[i].Days = append(cutoffs[i].Days, node.Weekday(d))
		}
	}
	return node.ProfileDeclaration{
		Revision: b.ProfileRevision, Timezone: b.Timezone, OperatingHours: hours, Holidays: b.Holidays,
		HandlingTimeMinutes: b.HandlingTimeMinutes, Cutoffs: cutoffs,
		ThroughputCap:    node.ThroughputCap{Value: b.ThroughputCap.Value, TimeUnit: node.TimeUnit(b.ThroughputCap.TimeUnit), Unit: b.ThroughputCap.Unit},
		SortDwellMinutes: b.SortDwellMinutes, Inbound: b.Inbound.limits(), FastAssortmentVolumeDm3: b.FastAssortmentVolumeDm3, DeclaredBy: node.DeclaredBy(b.DeclaredBy),
	}
}

type suspendBody struct {
	Reason string `json:"reason"`
}

type openLaneBody struct {
	OriginNodeID          string `json:"originNodeId"`
	DestinationNodeID     string `json:"destinationNodeId"`
	Mode                  string `json:"mode"`
	NominalTransitMinutes int    `json:"nominalTransitMinutes"`
}

func (b openLaneBody) command() usecases.OpenLaneCommand {
	return usecases.OpenLaneCommand{
		OriginNodeID: node.ID(b.OriginNodeID), DestinationNodeID: node.ID(b.DestinationNodeID),
		Mode: lane.Mode(b.Mode), NominalTransitMinutes: b.NominalTransitMinutes,
	}
}

type declareLaneCostBody struct {
	CostPerUnitCents int64 `json:"costPerUnitCents"`
}

func (b declareLaneCostBody) command(id string) usecases.DeclareLaneCostCommand {
	return usecases.DeclareLaneCostCommand{LaneID: lane.ID(id), CostPerUnitCents: b.CostPerUnitCents}
}

type declareLaneEmissionBody struct {
	GCo2ePerUnit int64 `json:"gCo2ePerUnit"`
}

func (b declareLaneEmissionBody) command(id string) usecases.DeclareLaneEmissionCommand {
	return usecases.DeclareLaneEmissionCommand{LaneID: lane.ID(id), GCo2ePerUnit: b.GCo2ePerUnit}
}

type carrierOptionBody struct {
	CarrierID           string `json:"carrierId"`
	HandoffNodeID       string `json:"handoffNodeId"`
	CostPerPackageCents int64  `json:"costPerPackageCents"`
	TransitMinutes      int    `json:"transitMinutes"`
}

type assignServiceAreaBody struct {
	DeliveryStationNodeID string              `json:"deliveryStationNodeId"`
	AssignmentVersion     int                 `json:"assignmentVersion"`
	DeliveryMode          string              `json:"deliveryMode"`
	Carriers              []carrierOptionBody `json:"carriers"`
}

func (b assignServiceAreaBody) command(prefix string) usecases.AssignServiceAreaCommand {
	cmd := usecases.AssignServiceAreaCommand{
		PostalPrefix:          servicearea.PostalPrefix(prefix),
		DeliveryStationNodeID: node.ID(b.DeliveryStationNodeID),
		AssignmentVersion:     b.AssignmentVersion,
		DeliveryMode:          servicearea.DeliveryMode(b.DeliveryMode),
		Carriers:              make([]usecases.CarrierOptionCommand, len(b.Carriers)),
	}
	for i, o := range b.Carriers {
		cmd.Carriers[i] = usecases.CarrierOptionCommand{
			CarrierID: o.CarrierID, HandoffNodeID: node.ID(o.HandoffNodeID),
			CostPerPackageCents: o.CostPerPackageCents, TransitMinutes: o.TransitMinutes,
		}
	}
	return cmd
}

type defineRegionBody struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (b defineRegionBody) command() usecases.DefineRegionCommand {
	return usecases.DefineRegionCommand{Code: b.Code, Name: b.Name}
}
