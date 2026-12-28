// Package csvexport writes usage records as CSV for a spreadsheet. It counts
// nothing itself: each day is what the statistics views are made from.
//
// The file is UTF-8 with a byte order mark and CRLF line ends, which Excel
// reads. Every text cell that a spreadsheet would take for a formula is
// prefixed with an apostrophe.
package csvexport

import (
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/outfile"
)

// Kind is what the rows are.
type Kind string

const (
	Intervals Kind = "intervals" // one row for each stretch of use
	Daily     Kind = "daily"     // one row for each app and day
)

var ErrRequest = errors.New("csvexport: invalid request")

// Interval is one counted stretch, within one day. Site is the website a
// browser's stretch was spent on, "" for none.
type Interval struct {
	Start, End          time.Time
	App, Category, Site string
}

// Total is what one app adds up to on one day, or the part of that on one site.
type Total struct {
	App, Category, Site string
	Seconds             int64
}

// Day is one local day. Offsets are its UTC offsets in seconds, in order.
type Day struct {
	Date      string
	Offsets   []int
	Intervals []Interval
	Totals    []Total
}

// Source reads one day.
type Source func(ctx context.Context, date string) (Day, error)

// Request is one export. From and To are dates, both included. Zone is the
// name of the time zone, if it has one worth showing.
type Request struct {
	Kind     Kind
	From, To string
	Zone     string
	// Language is that of the headings.
	Language lang.Lang
}

// Dates lists the days of the request.
func (r Request) Dates() ([]string, error) {
	from, err1 := time.Parse(time.DateOnly, r.From)
	to, err2 := time.Parse(time.DateOnly, r.To)
	if err1 != nil || err2 != nil || from.After(to) || r.Kind != Intervals && r.Kind != Daily {
		return nil, ErrRequest
	}
	if from.Year() < 1970 || to.Sub(from) > 200*366*24*time.Hour {
		return nil, ErrRequest
	}
	var out []string
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		out = append(out, day.Format(time.DateOnly))
	}
	return out, nil
}

// Write makes the file at target, a day at a time. progress may be nil.
func Write(ctx context.Context, target string, r Request, days Source, progress func(done, total int)) error {
	dates, err := r.Dates()
	if err != nil {
		return err
	}
	out, err := outfile.Create(target)
	if err != nil {
		return err
	}
	defer out.Discard()
	if _, err := out.WriteString("\ufeff"); err != nil {
		return err
	}
	w := csv.NewWriter(out)
	w.UseCRLF = true
	// The site is the last column, so that the others stay where they were.
	columns := []lang.Text{headDate, headStart, headEnd, headApp, headCategory, headSeconds, headZone, headSite}
	if r.Kind == Daily {
		columns = []lang.Text{headDate, headApp, headCategory, headSeconds, headZone, headSite}
	}
	var head []string
	for _, c := range columns {
		head = append(head, c.In(r.Language))
	}
	if err := w.Write(head); err != nil {
		return err
	}
	for i, date := range dates {
		if err := ctx.Err(); err != nil {
			return err
		}
		day, err := days(ctx, date)
		if err != nil {
			return err
		}
		if err := rows(w, r, date, day); err != nil {
			return err
		}
		if progress != nil {
			progress(i+1, len(dates))
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return out.Commit()
}

func rows(w *csv.Writer, r Request, date string, day Day) error {
	if r.Kind == Daily {
		zone := zoneText(r.Zone, day.Offsets...)
		// The longest app first, with its sites together, the longest first.
		apps := map[string]int64{}
		for _, t := range day.Totals {
			apps[t.App] += t.Seconds
		}
		totals := slices.Clone(day.Totals)
		slices.SortFunc(totals, func(a, b Total) int {
			return cmp.Or(cmp.Compare(apps[b.App], apps[a.App]), cmp.Compare(a.App, b.App), cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.Site, b.Site))
		})
		for _, t := range totals {
			if err := w.Write([]string{date, cell(t.App), cell(t.Category), strconv.FormatInt(t.Seconds, 10), zone, cell(t.Site)}); err != nil {
				return err
			}
		}
		return nil
	}
	for _, v := range day.Intervals {
		end := v.End.Format(time.TimeOnly)
		if v.End.Format(time.DateOnly) != date {
			end = "24:00:00" // up to the next midnight
		}
		_, from := v.Start.Zone()
		// The offset of the last second counted: the clock may change at the end.
		_, to := v.End.Add(-time.Second).Zone()
		err := w.Write([]string{date, v.Start.Format(time.TimeOnly), end, cell(v.App), cell(v.Category),
			strconv.FormatInt(v.End.Unix()-v.Start.Unix(), 10), zoneText(r.Zone, from, to), cell(v.Site)})
		if err != nil {
			return err
		}
	}
	return nil
}

// zoneText names the offsets in effect, such as "Europe/Berlin UTC+01:00/UTC+02:00".
func zoneText(name string, offsets ...int) string {
	var parts []string
	for _, off := range offsets {
		sign := '+'
		if off < 0 {
			sign, off = '-', -off
		}
		if part := fmt.Sprintf("UTC%c%02d:%02d", sign, off/3600, off/60%60); !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	text := strings.Join(parts, "/")
	if strings.Contains(name, "/") {
		text = name + " " + text
	}
	return cell(text)
}

// ZoneText is how a file names the time zone, for whoever shows it beforehand.
func ZoneText(name string, offset int) string { return zoneText(name, offset) }

// cell keeps a spreadsheet from running text as a formula.
func cell(s string) string {
	first, _ := utf8.DecodeRuneInString(s)
	if s != "" && strings.ContainsRune("=+-@\t\r\n＝＋－＠", first) {
		return "'" + s
	}
	return s
}
