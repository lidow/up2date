package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Holiday is a public holiday in one or more countries; it does not count as a working day.
type Holiday struct {
	Date      string   `toml:"date"`
	Name      string   `toml:"name"`
	Countries []string `toml:"countries"`
}

var holidayCountries = []string{"US", "GB", "FR", "DE", "NL", "BG"}

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// westernEaster: anonymous Gregorian algorithm (Meeus/Jones/Butcher).
func westernEaster(y int) time.Time {
	a, b, c := y%19, y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return ymd(y, time.Month(month), day)
}

// orthodoxEaster: Meeus Julian algorithm, converted to the Gregorian calendar (+13 days, 1900–2099).
func orthodoxEaster(y int) time.Time {
	a, b, c := y%4, y%7, y%19
	d := (19*c + 15) % 30
	e := (2*a + 4*b - d + 34) % 7
	month := (d + e + 114) / 31
	day := (d+e+114)%31 + 1
	return ymd(y, time.Month(month), day).AddDate(0, 0, 13)
}

// nthWeekday: n-th (1-based) weekday of a month; n = -1 is the last one.
func nthWeekday(y int, m time.Month, wd time.Weekday, n int) time.Time {
	if n < 0 {
		d := ymd(y, m+1, 1).AddDate(0, 0, -1)
		for d.Weekday() != wd {
			d = d.AddDate(0, 0, -1)
		}
		return d
	}
	d := ymd(y, m, 1)
	for d.Weekday() != wd {
		d = d.AddDate(0, 0, 1)
	}
	return d.AddDate(0, 0, 7*(n-1))
}

func weekend(t time.Time) bool { return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday }

// usObserved: federal rule, Saturday → Friday, Sunday → Monday.
func usObserved(t time.Time) time.Time {
	switch t.Weekday() {
	case time.Saturday:
		return t.AddDate(0, 0, -1)
	case time.Sunday:
		return t.AddDate(0, 0, 1)
	}
	return t
}

// generateHolidays computes the national public holidays of the six countries for the given years.
// US: federal holidays (observed dates). GB: England and Wales bank holidays with substitute days.
// FR, DE (nationwide), NL: national holidays. BG: Labour Code holidays; a fixed holiday on a weekend
// moves to the next working day (Easter days do not).
func generateHolidays(years []int) []Holiday {
	byDate := map[string]*Holiday{}
	add := func(t time.Time, name, country string) {
		key := t.Format("2006-01-02")
		h, ok := byDate[key]
		if !ok {
			h = &Holiday{Date: key}
			byDate[key] = h
		}
		if !strings.Contains(h.Name, name) {
			if h.Name != "" {
				h.Name += " / "
			}
			h.Name += name
		}
		for _, c := range h.Countries {
			if c == country {
				return
			}
		}
		h.Countries = append(h.Countries, country)
	}
	for _, y := range years {
		// United States (federal)
		add(usObserved(ymd(y, 1, 1)), "New Year's Day", "US")
		add(nthWeekday(y, 1, time.Monday, 3), "Martin Luther King Jr. Day", "US")
		add(nthWeekday(y, 2, time.Monday, 3), "Washington's Birthday", "US")
		add(nthWeekday(y, 5, time.Monday, -1), "Memorial Day", "US")
		add(usObserved(ymd(y, 6, 19)), "Juneteenth", "US")
		add(usObserved(ymd(y, 7, 4)), "Independence Day", "US")
		add(nthWeekday(y, 9, time.Monday, 1), "Labor Day", "US")
		add(nthWeekday(y, 10, time.Monday, 2), "Columbus Day", "US")
		add(usObserved(ymd(y, 11, 11)), "Veterans Day", "US")
		add(nthWeekday(y, 11, time.Thursday, 4), "Thanksgiving Day", "US")
		add(usObserved(ymd(y, 12, 25)), "Christmas Day", "US")
		if usObserved(ymd(y+1, 1, 1)).Year() == y { // next New Year observed on 31 Dec
			add(usObserved(ymd(y+1, 1, 1)), "New Year's Day (observed)", "US")
		}

		// Great Britain (England and Wales)
		e := westernEaster(y)
		ny := ymd(y, 1, 1)
		for weekend(ny) {
			ny = ny.AddDate(0, 0, 1)
		}
		add(ny, "New Year's Day", "GB")
		add(e.AddDate(0, 0, -2), "Good Friday", "GB")
		add(e.AddDate(0, 0, 1), "Easter Monday", "GB")
		add(nthWeekday(y, 5, time.Monday, 1), "Early May bank holiday", "GB")
		add(nthWeekday(y, 5, time.Monday, -1), "Spring bank holiday", "GB")
		add(nthWeekday(y, 8, time.Monday, -1), "Summer bank holiday", "GB")
		xmas, boxing := ymd(y, 12, 25), ymd(y, 12, 26)
		switch xmas.Weekday() {
		case time.Friday: // Boxing Day on Saturday → Monday 28
			add(xmas, "Christmas Day", "GB")
			add(ymd(y, 12, 28), "Boxing Day (substitute)", "GB")
		case time.Saturday:
			add(ymd(y, 12, 27), "Christmas Day (substitute)", "GB")
			add(ymd(y, 12, 28), "Boxing Day (substitute)", "GB")
		case time.Sunday:
			add(boxing, "Boxing Day", "GB")
			add(ymd(y, 12, 27), "Christmas Day (substitute)", "GB")
		default:
			add(xmas, "Christmas Day", "GB")
			add(boxing, "Boxing Day", "GB")
		}

		// France
		for _, f := range []struct {
			t    time.Time
			name string
		}{
			{ymd(y, 1, 1), "Jour de l'an"}, {e.AddDate(0, 0, 1), "Lundi de Pâques"}, {ymd(y, 5, 1), "Fête du Travail"},
			{ymd(y, 5, 8), "Victoire 1945"}, {e.AddDate(0, 0, 39), "Ascension"}, {e.AddDate(0, 0, 50), "Lundi de Pentecôte"},
			{ymd(y, 7, 14), "Fête nationale"}, {ymd(y, 8, 15), "Assomption"}, {ymd(y, 11, 1), "Toussaint"},
			{ymd(y, 11, 11), "Armistice 1918"}, {ymd(y, 12, 25), "Noël"},
		} {
			add(f.t, f.name, "FR")
		}

		// Germany (nationwide)
		for _, f := range []struct {
			t    time.Time
			name string
		}{
			{ymd(y, 1, 1), "Neujahr"}, {e.AddDate(0, 0, -2), "Karfreitag"}, {e.AddDate(0, 0, 1), "Ostermontag"},
			{ymd(y, 5, 1), "Tag der Arbeit"}, {e.AddDate(0, 0, 39), "Christi Himmelfahrt"}, {e.AddDate(0, 0, 50), "Pfingstmontag"},
			{ymd(y, 10, 3), "Tag der Deutschen Einheit"}, {ymd(y, 12, 25), "1. Weihnachtstag"}, {ymd(y, 12, 26), "2. Weihnachtstag"},
		} {
			add(f.t, f.name, "DE")
		}

		// Netherlands
		kings := ymd(y, 4, 27)
		if kings.Weekday() == time.Sunday {
			kings = kings.AddDate(0, 0, -1)
		}
		for _, f := range []struct {
			t    time.Time
			name string
		}{
			{ymd(y, 1, 1), "Nieuwjaarsdag"}, {e.AddDate(0, 0, 1), "Tweede Paasdag"}, {kings, "Koningsdag"},
			{e.AddDate(0, 0, 39), "Hemelvaartsdag"}, {e.AddDate(0, 0, 50), "Tweede Pinksterdag"},
			{ymd(y, 12, 25), "Eerste Kerstdag"}, {ymd(y, 12, 26), "Tweede Kerstdag"},
		} {
			add(f.t, f.name, "NL")
		}
		if y%5 == 0 { // Liberation Day is a day off for most employers in lustrum years
			add(ymd(y, 5, 5), "Bevrijdingsdag", "NL")
		}

		// Bulgaria
		oe := orthodoxEaster(y)
		add(oe.AddDate(0, 0, -2), "Разпети петък (Good Friday)", "BG")
		add(oe.AddDate(0, 0, -1), "Велика събота (Holy Saturday)", "BG")
		add(oe, "Великден (Easter)", "BG")
		add(oe.AddDate(0, 0, 1), "Великден (Easter Monday)", "BG")
		taken := map[string]bool{}
		for _, d := range []time.Time{oe.AddDate(0, 0, -2), oe.AddDate(0, 0, -1), oe, oe.AddDate(0, 0, 1)} {
			taken[d.Format("2006-01-02")] = true
		}
		fixed := []struct {
			t    time.Time
			name string
		}{
			{ymd(y, 1, 1), "Нова година (New Year)"}, {ymd(y, 3, 3), "Ден на Освобождението (Liberation Day)"},
			{ymd(y, 5, 1), "Ден на труда (Labour Day)"}, {ymd(y, 5, 6), "Гергьовден (St George's Day)"},
			{ymd(y, 5, 24), "Ден на просветата и културата (Culture Day)"}, {ymd(y, 9, 6), "Ден на Съединението (Unification Day)"},
			{ymd(y, 9, 22), "Ден на Независимостта (Independence Day)"}, {ymd(y, 12, 24), "Бъдни вечер (Christmas Eve)"},
			{ymd(y, 12, 25), "Коледа (Christmas)"}, {ymd(y, 12, 26), "Коледа (Christmas, 2nd day)"},
		}
		for _, f := range fixed {
			add(f.t, f.name, "BG")
			taken[f.t.Format("2006-01-02")] = true
		}
		for _, f := range fixed {
			if !weekend(f.t) {
				continue
			}
			d := f.t.AddDate(0, 0, 1)
			for weekend(d) || taken[d.Format("2006-01-02")] {
				d = d.AddDate(0, 0, 1)
			}
			taken[d.Format("2006-01-02")] = true
			add(d, f.name+" — moved", "BG")
		}
	}
	list := make([]Holiday, 0, len(byDate))
	for _, h := range byDate {
		sort.SliceStable(h.Countries, func(i, j int) bool { return countryIndex(h.Countries[i]) < countryIndex(h.Countries[j]) })
		list = append(list, *h)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Date < list[j].Date })
	return list
}

func countryIndex(c string) int {
	for i, x := range holidayCountries {
		if x == c {
			return i
		}
	}
	return len(holidayCountries)
}

// holidayDates merges the generated table and the plain holidays list.
func (a *app) holidays() map[string]bool {
	m := map[string]bool{}
	for _, d := range a.cfg.Holidays {
		m[d] = true
	}
	for _, h := range a.cfg.Holiday {
		m[h.Date] = true
	}
	return m
}

// holidayWarning is non-empty when no holiday after today is configured: the table needs a refresh.
func (a *app) holidayWarning() string {
	today := a.now().In(time.Local).Format("2006-01-02")
	for d := range a.holidays() {
		if d > today {
			return ""
		}
	}
	return "no upcoming holidays in ~/.config/" + name + "/config.toml; run: " + name + " holidays refresh"
}

const (
	holidaysBegin = "# BEGIN holidays — generated by `up2date holidays refresh`; edits between the markers are replaced"
	holidaysEnd   = "# END holidays"
)

// renderHolidays is the generated TOML block ([[holiday]] tables must follow every top-level key).
func renderHolidays(list []Holiday, years []int) string {
	var b strings.Builder
	ys := make([]string, len(years))
	for i, y := range years {
		ys[i] = strconv.Itoa(y)
	}
	fmt.Fprintf(&b, "%s\n# Years %s; countries %s. Generated %s by up2date %s.\n", holidaysBegin, strings.Join(ys, ", "), strings.Join(holidayCountries, ", "), time.Now().Format("2006-01-02"), version)
	for _, h := range list {
		fmt.Fprintf(&b, "\n[[holiday]]\ndate = %q\nname = %q\ncountries = [", h.Date, h.Name)
		for i, c := range h.Countries {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", c)
		}
		b.WriteString("]\n")
	}
	b.WriteString(holidaysEnd + "\n")
	return b.String()
}

// replaceHolidayBlock swaps the generated block in an existing config, or appends it.
func replaceHolidayBlock(config, block string) string {
	if i := strings.Index(config, holidaysBegin); i >= 0 {
		if j := strings.Index(config[i:], holidaysEnd); j >= 0 {
			end := i + j + len(holidaysEnd)
			if end < len(config) && config[end] == '\n' {
				end++
			}
			return config[:i] + block + config[end:]
		}
	}
	if config != "" && !strings.HasSuffix(config, "\n") {
		config += "\n"
	}
	if config != "" {
		config += "\n"
	}
	return config + block
}

const defaultConfig = `# up2date — https://github.com/lidow/up2date (docs/config.md)
cooldown_workdays = 3   # working days a version must have been public
holidays = []           # extra non-working dates (YYYY-MM-DD) besides the generated table below
hold = []               # packages never upgraded, e.g. ["npm"]
`

func (a *app) cmdHolidays(args []string) error {
	if len(args) == 0 {
		today := a.now().In(time.Local).Format("2006-01-02")
		n := 0
		for _, h := range a.cfg.Holiday {
			if h.Date >= today {
				fmt.Fprintf(a.stdout, "%s  %s  %-17s %s\n", h.Date, dayName(h.Date), strings.Join(h.Countries, ","), h.Name)
				n++
			}
		}
		if w := a.holidayWarning(); w != "" {
			fmt.Fprintln(a.stdout, "warning:", w)
			return exitf(1, "")
		}
		fmt.Fprintf(a.stdout, "\n%d upcoming holiday(s) in %s\n", n, a.configPath())
		return nil
	}
	if args[0] != "refresh" {
		return exitf(2, "usage: up2date holidays [refresh [--years 2026,2027]]")
	}
	y := a.now().Year()
	years := []int{y, y + 1}
	if len(args) == 3 && args[1] == "--years" {
		years = nil
		for _, s := range strings.Split(args[2], ",") {
			v, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil || v < 1900 || v > 2099 {
				return exitf(2, "holidays: bad year %q", s)
			}
			years = append(years, v)
		}
	} else if len(args) != 1 {
		return exitf(2, "usage: up2date holidays [refresh [--years 2026,2027]]")
	}
	list := generateHolidays(years)
	path := a.configPath()
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(old)
	if content == "" {
		content = defaultConfig
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if len(old) > 0 {
		_ = os.WriteFile(path+".bak", old, 0o644)
	}
	if err := os.WriteFile(path, []byte(replaceHolidayBlock(content, renderHolidays(list, years))), 0o644); err != nil {
		return err
	}
	weekdays := 0
	for _, h := range list {
		if t, _ := time.Parse("2006-01-02", h.Date); !weekend(t) {
			weekdays++
		}
	}
	fmt.Fprintf(a.stdout, "wrote %d holiday date(s) (%d on weekdays) for %v to %s\n", len(list), weekdays, years, path)
	a.logLine("holidays refresh: %d dates for %v", len(list), years)
	return nil
}

func dayName(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return "   "
	}
	return t.Format("Mon")
}
