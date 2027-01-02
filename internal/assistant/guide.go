package assistant

import (
	"encoding/json"
	"fmt"
	"strings"

	"tuesdaisy/docs"
)

var guideTool = tool("read_guide", "Read a part of your user guide: how to use you, the page, and how to set things up. Take the part whose heading fits; read another if the answer is not in it.",
	`"section":{"type":"string","enum":`+guideNames()+`}`, `"section"`)

func guideNames() string {
	var names []string
	for _, s := range docs.Sections {
		names = append(names, s.Name)
	}
	out, err := json.Marshal(names)
	if err != nil {
		panic(err) // not with strings
	}
	return string(out)
}

// readGuide gives a part of the docs. They come with the program, so unlike a web
// page this is no outside text.
func (a *Assistant) readGuide(name string) (string, error) {
	for _, s := range docs.Sections {
		if s.Name == name {
			return "From your user guide, for the version that is running. Answer in your own words, only what they need. " + a.whoSetsUp() + "\n\n" + s.Text, nil
		}
	}
	return "", fmt.Errorf("the guide has no part %q", name)
}

// whoSetsUp says whether the user can change how the program is set up.
func (a *Assistant) whoSetsUp() string {
	if a.Guest {
		return "This user was let in by the owner of this machine. Variables, the configuration file, People and restoring backups are for the owner, so send them there for those. Their own accounts they add under Connections."
	}
	return "This user is the owner, who can change all of it. Variables and the configuration file are set on the machine, not by you."
}

// explainStart is for someone who is new: what there is to do with what is set up.
func (a *Assistant) explainStart() []string {
	links := a.Connected()
	can := []string{
		"Talk as to a person, in one conversation that goes on. There are no commands and no new chats. You remember what matters, and can search the rest.",
		"Ask you to remember something, correct it or forget it: 'remember that I am allergic to nuts'.",
		"Reminders, and checks that you carry out later: 'remind me at five to call mum'.",
		"Lists: 'put milk on groceries'. Also under Lists in the menu.",
		"Places to go some day: 'if I am ever in Budapest, I want to see the baths'. Places and guides from Apple Maps can be imported under Places.",
		"A morning brief every day, at a time they choose, or not at all.",
		"Change your tone: 'less teasing'.",
	}
	var missing []string
	for _, one := range []struct {
		on        bool
		can, lack string
	}{
		{links.Calendars != nil || len(links.Outside) > 0, "Their calendars are connected: 'what do I have on Friday?'", "Their calendar: they can add it under Connections in the menu. It makes the brief and the cards much more useful."},
		{len(links.Mail) > 0, "Their mail is connected: 'anything important in my mail?' You cannot send mail.", "Their mail: they can add it under Connections. You only read it, unless they let you sort or write drafts."},
		{a.Web.CanSearch(), "Search the web for them.", "Searching the web: the owner sets that up."},
		{a.Flights != nil, "Follow flights for delays and gates.", "Following flights: the owner sets that up."},
		{a.Parcels != nil && a.Parcels.Follows(), "Follow parcels: 'follow my keyboard, the number is ...'.", "Following parcels: the owner sets that up."},
		{links.Music != nil, "Play music on their speakers: 'put on some jazz in the kitchen'.", "Music on their speakers: they can add Music Assistant or Plex under Connections, if they have one."},
		{a.Trains != nil, "Find trains.", "Finding trains: the owner sets that up."},
	} {
		if one.on {
			can = append(can, one.can)
		} else {
			missing = append(missing, one.lack)
		}
	}
	if a.CanShare() {
		can = append(can, "Share a list with the others in the household: 'share groceries'.")
	}
	out := []string{
		"Do not recite this. Say in a few lines what you are and two or three things that fit them, then offer one to try now or to set up. Go on from what they answer, one step at a time.",
		"They can do this now:\n  - " + strings.Join(can, "\n  - "),
	}
	if len(missing) > 0 {
		out = append(out, "Not set up yet:\n  - "+strings.Join(missing, "\n  - "))
	}
	return append(out,
		"Good to do first: tell you their name and the town they live in, add a calendar, and turn on notifications under Timers on each device. On an iPhone the page has to be on the home screen for that.",
		"Good to know: some changes wait for a tap on Approve, and saying yes in the chat does not do it. They can ask at any time what you keep and who can see it. A password never goes in the chat.",
		a.whoSetsUp(),
		"For how something works in detail, use read_guide.")
}
