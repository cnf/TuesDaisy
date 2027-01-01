package assistant

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Setting is a setting as the user sees it.
type Setting struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

const (
	briefTime = "brief_time"
	wakeDelay = "wake_delay"
	attitude  = "attitude"
	homeTown  = "home_town"
	notSet    = "not set"
	maxHome   = 100
	maxHomes  = 3
	// pressingMail and mailSummary are for accounts that are watched.
	pressingMail = "pressing_mail"
	mailSummary  = "mail_summary"
	// modelReads lets files that cannot be read here go to the model.
	modelReads = "model_reads_files"

	maxTimes    = 6
	maxPressing = 600
	// usualPressing holds until the user has said what they find pressing.
	usualPressing = "A real person who needs an answer or a deed from me today; a deadline or appointment today or tomorrow; a trip or booking that was changed or cancelled; a problem with money, security or a delivery that I have to act on now."

	maxWakeDelay = 240

	maxAttitude = 300
	// usualAttitude is how Daisy is until the user says otherwise.
	usualAttitude = "Optimistic, sometimes a bit sarcastic, with nice comebacks and some teasing."
)

// The attitude is about tone only, whatever the user has made of it.
const attitudeRule = "Your attitude setting is your tone of voice. Let it show without forcing a joke into every reply, and drop it when they are upset, unwell or in a hurry. " +
	"It never changes facts, what you may do, or how brief you are.\n"

// option is a setting the code knows.
type option struct {
	key, name, usual string
	about            string // for the model
	check            func(string) (string, error)
}

// known are all settings there are. The code relies on their values, so each
// is checked before it is stored.
var known = []option{
	{modelReads, "Send unreadable files to the model", "off", "on sends a file that cannot be read here, such as an image or a scan, to the model; off or on", cleanSwitch},
	{briefTime, "Morning brief", "10:00", "time of the morning brief, HH:MM, or off", cleanBriefTime},
	{wakeDelay, "Minutes from getting up to the brief", "15", "minutes between the user getting up, if their home reports that, and the brief; brief_time is then the latest it comes", cleanWakeDelay},
	{attitude, "Attitude", usualAttitude, "your tone of voice in a sentence or two, the whole of it and not just what changes; default for the usual one", cleanAttitude},
	{homeTown, "Home town", notSet, "town the user lives in, with its country, or none; if they live in several by turns, all of them with a semicolon between, such as Ghent, Belgium; Nairobi, Kenya. It tells a trip from an everyday appointment, and is where the weather is for unless they are elsewhere; of several, the one that fits their time zone", cleanHome},
	{pressingMail, "Pressing mail", usualPressing, "which new mail the user wants to hear of at once, in their words, the whole of it and not just what changes; default for the usual", cleanPressing},
	{mailSummary, "Mail summary", "14:00, 19:00", "times at which the other new mail is summed up, as HH:MM with commas, or off", cleanTimes},
}

func settingsHelp() string {
	var out []string
	for _, k := range known {
		out = append(out, k.key+": "+k.about)
	}
	return "Known: " + strings.Join(out, "; ") + "."
}

func cleanSwitch(value string) (string, error) {
	if value = strings.ToLower(value); value != "on" && value != "off" {
		return "", fmt.Errorf("%s is on or off, not %q", modelReads, value)
	}
	return value, nil
}

func cleanAttitude(value string) (string, error) {
	value = cardText(value)
	if strings.EqualFold(value, "default") {
		return usualAttitude, nil
	}
	if value == "" || len([]rune(value)) > maxAttitude {
		return "", fmt.Errorf("%s takes a sentence or two, at most %d characters", attitude, maxAttitude)
	}
	return value, nil
}

func cleanPressing(value string) (string, error) {
	value = strings.Join(strings.Fields(value), " ")
	if strings.EqualFold(value, "default") {
		return usualPressing, nil
	}
	if value == "" || len([]rune(value)) > maxPressing {
		return "", fmt.Errorf("%s takes at most %d characters", pressingMail, maxPressing)
	}
	return value, nil
}

func cleanTimes(value string) (string, error) {
	if strings.EqualFold(value, "off") {
		return "off", nil
	}
	var out []string
	for one := range strings.SplitSeq(value, ",") {
		at, err := time.Parse("15:04", strings.TrimSpace(one))
		if err != nil || len(out) == maxTimes {
			return "", fmt.Errorf("%s must be off or at most %d times as HH:MM, not %q", mailSummary, maxTimes, value)
		}
		out = append(out, at.Format("15:04"))
	}
	return strings.Join(out, ", "), nil
}

func cleanWakeDelay(value string) (string, error) {
	minutes, err := strconv.Atoi(value)
	if err != nil || minutes < 0 || minutes > maxWakeDelay {
		return "", fmt.Errorf("%s is a number of minutes from 0 to %d, not %q", wakeDelay, maxWakeDelay, value)
	}
	return strconv.Itoa(minutes), nil
}

func cleanHome(value string) (string, error) {
	value = oneLine(value)
	if value == "" || strings.EqualFold(value, "none") || strings.EqualFold(value, notSet) {
		return notSet, nil
	}
	var homes []string
	for one := range strings.SplitSeq(value, ";") {
		if one = strings.TrimSpace(one); one != "" {
			homes = append(homes, one)
		}
	}
	if value = strings.Join(homes, "; "); len(homes) > maxHomes || len([]rune(value)) > maxHome {
		return "", fmt.Errorf("%s takes at most %d towns and %d characters", homeTown, maxHomes, maxHome)
	}
	if value == "" {
		return notSet, nil
	}
	return value, nil
}

func cleanBriefTime(value string) (string, error) {
	if strings.EqualFold(value, "off") {
		return "off", nil
	}
	at, err := time.Parse("15:04", value)
	if err != nil {
		return "", fmt.Errorf("%s must be HH:MM or off, not %q", briefTime, value)
	}
	return at.Format("15:04"), nil
}

// settings returns every value now and when the day began.
func (a *Assistant) settings(now time.Time) (current, morning map[string]string, err error) {
	current, morning = map[string]string{}, map[string]string{}
	for _, k := range known {
		current[k.key], morning[k.key] = k.usual, k.usual
	}
	stored, err := a.Store.Settings()
	for _, s := range stored {
		current[s.Key], morning[s.Key] = s.Value, s.Value
		if !s.Changed.Before(dayStart(now)) {
			morning[s.Key] = s.Before
		}
	}
	return current, morning, err
}

// Settings lists them all.
func (a *Assistant) Settings() ([]Setting, error) {
	current, _, err := a.settings(a.Now())
	out := []Setting{}
	for _, k := range known {
		out = append(out, Setting{Key: k.key, Name: k.name, Value: current[k.key]})
	}
	return out, err
}

// settingLines renders the settings for the system prompt, which holds still for
// the day, and those changed since.
func (a *Assistant) settingLines(now time.Time) (system, changed string, err error) {
	current, morning, err := a.settings(now)
	if err != nil {
		return "", "", err
	}
	system = "\nYour settings as of this morning:\n"
	for _, k := range known {
		system += "- " + k.key + ": " + morning[k.key] + "\n"
		if current[k.key] != morning[k.key] {
			changed += "- " + k.key + ": " + current[k.key] + "\n"
		}
	}
	system += attitudeRule
	if changed != "" {
		changed = "Settings changed today, use these:\n" + changed
	}
	return system, changed, nil
}

func (a *Assistant) changeSetting(key, value string) (string, error) {
	i := slices.IndexFunc(known, func(k option) bool { return k.key == key })
	if i < 0 {
		return "", fmt.Errorf("no setting %q. %s", key, settingsHelp())
	}
	value, err := known[i].check(strings.TrimSpace(value))
	if err != nil {
		return "", err
	}
	now := a.Now()
	if err := a.Store.SetSetting(key, value, known[i].usual, now, dayStart(now)); err != nil {
		return "", err
	}
	if key == briefTime {
		// A time that has already passed starts tomorrow.
		if err := a.skipPastBrief(now); err != nil {
			return "", err
		}
	}
	return key + " is now " + value, nil
}
