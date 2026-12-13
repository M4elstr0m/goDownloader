package engine

import (
	"fmt"
	"time"
)

type ScheduleRule struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
	Days    []int  `json:"days"`
	Action  string `json:"action"`
	Value   int64  `json:"value"`
}

var scheduleActions = map[string]bool{"start": true, "stop": true, "pause": true, "resume": true, "speedlimit": true, "maxparallel": true}

func ValidateSchedules(rules []ScheduleRule) error {
	for i, r := range rules {
		if _, err := time.Parse("15:04", r.Time); err != nil {
			return fmt.Errorf("schedule %d: time must look like 23:30", i+1)
		}
		if !scheduleActions[r.Action] {
			return fmt.Errorf("schedule %d: unknown action %q", i+1, r.Action)
		}
		for _, d := range r.Days {
			if d < 0 || d > 6 {
				return fmt.Errorf("schedule %d: day %d is not between 0 (Sunday) and 6", i+1, d)
			}
		}
		if r.Action == "speedlimit" && r.Value < 0 {
			return fmt.Errorf("schedule %d: speed limit cannot be negative", i+1)
		}
		if r.Action == "maxparallel" && (r.Value < 1 || r.Value > 20) {
			return fmt.Errorf("schedule %d: parallel downloads must be 1 to 20", i+1)
		}
	}
	return nil
}

func (r ScheduleRule) Due(now time.Time) bool {
	if !r.Enabled || now.Format("15:04") != r.Time {
		return false
	}
	if len(r.Days) == 0 {
		return true
	}
	for _, d := range r.Days {
		if d == int(now.Weekday()) {
			return true
		}
	}
	return false
}
