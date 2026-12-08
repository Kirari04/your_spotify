package listeningstory

import (
	"math"

	"github.com/Kirari04/your_spotify/internal/stats"
)

type DayPart string

const (
	Morning   DayPart = "morning"
	Afternoon DayPart = "afternoon"
	Evening   DayPart = "evening"
	Night     DayPart = "night"
)

type ListeningRhythm struct {
	Part          DayPart // Empty when the year has the same rhythm as its comparison.
	Share         int     // Percentage of listening time in this part.
	PreviousShare int
	Compared      bool
}

// listeningRhythm chooses the biggest change in share by time of day. With
// no preceding listens, it chooses the part with the highest share per hour.
func listeningRhythm(current, previous stats.ListeningOverview) ListeningRhythm {
	parts := [4]DayPart{Morning, Afternoon, Evening, Night}
	widths := [4]int{6, 6, 5, 7}
	shares := dayPartShares(current.Heatmap)
	best := 0
	if previous.Plays == 0 {
		for i := 1; i < len(parts); i++ {
			if shares[i]*widths[best] > shares[best]*widths[i] {
				best = i
			}
		}
		return ListeningRhythm{Part: parts[best], Share: shares[best]}
	}
	before := dayPartShares(previous.Heatmap)
	for i := 1; i < len(parts); i++ {
		if shares[i]-before[i] > shares[best]-before[best] {
			best = i
		}
	}
	if shares[best]-before[best] < 3 {
		return ListeningRhythm{Compared: true}
	}
	return ListeningRhythm{Part: parts[best], Share: shares[best], PreviousShare: before[best], Compared: true}
}

func dayPartShares(cells []stats.HeatmapCell) [4]int {
	var totals [4]int64
	var duration int64
	for _, cell := range cells {
		switch {
		case cell.Hour >= 5 && cell.Hour < 11:
			totals[0] += cell.DurationMS
		case cell.Hour >= 11 && cell.Hour < 17:
			totals[1] += cell.DurationMS
		case cell.Hour >= 17 && cell.Hour < 22:
			totals[2] += cell.DurationMS
		default:
			totals[3] += cell.DurationMS
		}
		duration += cell.DurationMS
	}
	var shares [4]int
	if duration > 0 {
		for i, total := range totals {
			shares[i] = int(math.Round(float64(total) / float64(duration) * 100))
		}
	}
	return shares
}
