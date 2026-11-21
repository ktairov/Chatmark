package tasks

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"chatmark/internal/conversation"
)

func clock(s conversation.Schedule) (int, int, error) {
	hour, minute, ok := strings.Cut(s.Time, ":")
	h, errH := strconv.Atoi(hour)
	m, errM := strconv.Atoi(minute)
	if !ok || errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, errors.New("Choose a time in HH:MM format")
	}
	return h, m, nil
}

func ValidateSchedule(s conversation.Schedule) error {
	switch s.Frequency {
	case "interval":
		if s.IntervalMinutes == nil || *s.IntervalMinutes < 1 || *s.IntervalMinutes > 525600 {
			return errors.New("Choose a whole-minute interval from 1 to 525600")
		}
	case "daily", "weekly":
		if _, _, err := clock(s); err != nil {
			return err
		}
		if s.Frequency == "weekly" && len(s.Days) == 0 || slices.ContainsFunc(s.Days, func(day int) bool { return day < 0 || day > 6 }) {
			return errors.New("Choose valid days for the weekly schedule")
		}
	default:
		return errors.New("Unknown schedule frequency")
	}
	return nil
}

func Slot(s conversation.Schedule, now time.Time, future bool) time.Time {
	if ValidateSchedule(s) != nil {
		return time.Time{}
	}
	if s.Frequency == "interval" {
		seconds := int64(*s.IntervalMinutes) * 60
		unix := now.Unix()
		slot := unix - (unix%seconds+seconds)%seconds
		if future {
			slot += seconds
		}
		return time.Unix(slot, 0).In(now.Location())
	}
	h, m, _ := clock(s)
	for offset := 0; offset <= 8; offset++ {
		days := offset
		if !future {
			days = -days
		}
		date := now.AddDate(0, 0, days)
		if s.Frequency == "weekly" && !slices.Contains(s.Days, int(date.Weekday())) {
			continue
		}
		slot := time.Date(date.Year(), date.Month(), date.Day(), h, m, 0, 0, date.Location())
		if slot.Hour() != h || slot.Minute() != m {
			continue // The local clock skipped this time.
		}
		// If a fold repeats the local time, legacy Chatmark uses the earlier copy.
		_, zone := slot.Zone()
		_, prior := slot.Add(-4 * time.Hour).Zone()
		if prior > zone {
			earlier := slot.Add(time.Duration(zone-prior) * time.Second)
			if earlier.Hour() == h && earlier.Minute() == m {
				slot = earlier
			}
		}
		if slot.After(now) == future {
			return slot
		}
	}
	return time.Time{}
}

func SlotID(s conversation.Schedule, slot time.Time) string {
	if s.Frequency == "interval" {
		return fmt.Sprintf("interval-%d-%d", *s.IntervalMinutes, slot.Unix())
	}
	return slot.Format("2006-01-02-1504")
}

func activeFor(task conversation.Task, slot time.Time) bool {
	activated := task.CreatedAt
	if task.ScheduledAfter != nil {
		activated = *task.ScheduledAfter
	}
	at, err := time.Parse(time.RFC3339Nano, activated)
	return err != nil || !slot.Before(at)
}
