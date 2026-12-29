package rp

import (
	"context"
	"encoding/json"
	"fmt"
)

// CloneOptions are the caller-facing knobs for cloning a mesocycle.
type CloneOptions struct {
	// Name for the new mesocycle. Empty means "use the source name".
	Name string
	// SourceWeek is the zero-based week whose workout structure is copied.
	SourceWeek int
	// Weeks is the week count for the new block. Zero means "same as source".
	Weeks int
	// Priorities overrides, keyed the way MuscleGroupID accepts (id-as-string
	// or alias). Tiers use upstream names: maintain|grow|emphasize. The FULL
	// merged map is sent regardless — the upstream rejects partial maps.
	Priorities map[string]string
	// GetRecced asks RP to recommend weights for the new block. The web app
	// sends true for a copy; default true here.
	GetRecced bool
	// RecceSet reports whether GetRecced was set explicitly by the caller.
	recceSet bool
}

// SetRecced marks GetRecced as explicitly chosen, so false survives the default.
func (o *CloneOptions) SetRecced(v bool) *CloneOptions {
	o.GetRecced = v
	o.recceSet = true
	return o
}

// cloneSource is the slice of the upstream mesocycle payload a clone needs.
// Everything else (ids, timestamps, sets, statuses) is deliberately not read:
// RP generates those for the new block.
type cloneSource struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	Days      int    `json:"days"`
	MicroRirs string `json:"microRirs"`
	Weeks     []struct {
		Days []struct {
			Label     string `json:"label"`
			Exercises []struct {
				ExerciseID int `json:"exerciseId"`
			} `json:"exercises"`
		} `json:"days"`
	} `json:"weeks"`
	Priorities map[string]struct {
		MuscleGroupID  int    `json:"muscleGroupId"`
		MgPriorityType string `json:"mgPriorityType"`
	} `json:"priorities"`
}

// BuildClonePayload turns a source mesocycle's upstream payload into the body
// POST /mesocycles expects.
//
// Verified against the live API on 2026-12-29 (cycle 28 -> new cycle):
//
//	{name, weeks, days:[{label, exercises:[{exerciseId}]}], unit, priorities,
//	 sourceTemplateId: nil, sourceMesoId: <source id>, sourceMesoMicroIndex: N,
//	 getRecced: true}
//
// Two upstream rules learned the hard way and enforced here:
//   - `days` must be the array (label + exerciseId list). A bare day COUNT is
//     accepted by the JSON parser and then 500s server-side.
//   - sourceTemplateId and sourceMesoId are mutually exclusive; sending both is
//     a 400 ("cannot have sourceTemplateId and sourceMesoId").
//
// microRirs is intentionally not sent: when sourceMesoId is present the new
// cycle inherits the source's progression, and supplying microRirs overrides it.
func BuildClonePayload(source json.RawMessage, opts CloneOptions) (json.RawMessage, error) {
	var src cloneSource
	if err := json.Unmarshal(source, &src); err != nil {
		return nil, fmt.Errorf("decode source mesocycle: %w", err)
	}
	if src.ID == 0 {
		return nil, fmt.Errorf("source mesocycle has no id; cannot clone")
	}
	if len(src.Weeks) == 0 {
		return nil, fmt.Errorf("source mesocycle has no weeks; cannot clone")
	}
	if opts.SourceWeek < 0 || opts.SourceWeek >= len(src.Weeks) {
		return nil, fmt.Errorf("sourceWeek %d out of range (source has %d weeks)", opts.SourceWeek, len(src.Weeks))
	}

	week := src.Weeks[opts.SourceWeek]
	if len(week.Days) == 0 {
		return nil, fmt.Errorf("source week %d has no days", opts.SourceWeek)
	}

	days := make([]map[string]any, 0, len(week.Days))
	for _, d := range week.Days {
		exs := make([]map[string]any, 0, len(d.Exercises))
		for _, e := range d.Exercises {
			if e.ExerciseID == 0 {
				// A slot with no exercise bound is not clonable — copying it
				// silently would create an empty slot in the new block.
				return nil, fmt.Errorf("day %q has an exercise slot with no exerciseId", d.Label)
			}
			exs = append(exs, map[string]any{"exerciseId": e.ExerciseID})
		}
		days = append(days, map[string]any{"label": d.Label, "exercises": exs})
	}

	name := opts.Name
	if name == "" {
		name = src.Name
	}
	weeks := opts.Weeks
	if weeks == 0 {
		weeks = len(src.Weeks)
	}
	if weeks < 1 {
		return nil, fmt.Errorf("weeks must be >= 1")
	}
	unit := src.Unit
	if unit == "" {
		unit = "lb"
	}

	// Full priority map, starting from the source's current tiers.
	priorities := map[string]any{}
	for _, p := range src.Priorities {
		priorities[fmt.Sprint(p.MuscleGroupID)] = map[string]any{
			"muscleGroupId":  p.MuscleGroupID,
			"mgPriorityType": p.MgPriorityType,
		}
	}
	for mg, tier := range opts.Priorities {
		switch tier {
		case "maintain", "grow", "emphasize":
		default:
			return nil, fmt.Errorf("invalid priority tier %q", tier)
		}
		mid, err := MuscleGroupID(mg)
		if err != nil {
			return nil, err
		}
		priorities[fmt.Sprint(mid)] = map[string]any{
			"muscleGroupId":  mid,
			"mgPriorityType": tier,
		}
	}
	if len(priorities) == 0 {
		return nil, fmt.Errorf("could not determine priorities; refusing to clone without them")
	}

	getRecced := true
	if opts.recceSet {
		getRecced = opts.GetRecced
	}

	body := map[string]any{
		"name":                 name,
		"weeks":                weeks,
		"days":                 days,
		"unit":                 unit,
		"priorities":           priorities,
		"sourceTemplateId":     nil,
		"sourceMesoId":         src.ID,
		"sourceMesoMicroIndex": opts.SourceWeek,
		"getRecced":            getRecced,
	}
	return json.Marshal(body)
}

// CloneMesocycle reads the source mesocycle, builds the clone payload and
// creates the new mesocycle upstream. Returns the new mesocycle's raw payload.
func (c *Client) CloneMesocycle(ctx context.Context, sourceKey string, opts CloneOptions) (json.RawMessage, error) {
	source, err := c.GetMesocycle(ctx, sourceKey)
	if err != nil {
		return nil, err
	}
	payload, err := BuildClonePayload(source, opts)
	if err != nil {
		return nil, err
	}
	return c.CreateMesocycle(ctx, payload)
}
