package backup

import "time"

// lastDue is the latest scheduled time at or before now.
func lastDue(now time.Time, hour int) time.Time {
	d := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if d.After(now) {
		d = time.Date(now.Year(), now.Month(), now.Day()-1, hour, 0, 0, 0, now.Location())
	}
	return d
}

func nextDue(now time.Time, hour int) time.Time {
	d := lastDue(now, hour)
	return time.Date(d.Year(), d.Month(), d.Day()+1, hour, 0, 0, 0, d.Location())
}

// due reports whether a scheduled backup should start, given when the last
// one started. Missing the hour, such as while the API was down, makes one
// due until the next.
func due(now time.Time, hour int, last time.Time) bool {
	return hour >= 0 && last.Before(lastDue(now, hour))
}
