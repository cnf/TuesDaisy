package assistant

import (
	"fmt"
	"strings"
	"time"

	"tuesdaisy/internal/archive"
	"tuesdaisy/internal/music"
	"tuesdaisy/internal/store"
)

// explainRule has the model look things up about itself rather than guess.
const explainRule = "\nWhen the user asks what you keep or know of them, who can see it, where it goes, or what forgetting, removing, sharing or another action does, look with explain_self first. " +
	"When they are new, or ask what you can do or how you work, use its topic start. For how to use or set up something, look in read_guide. Do not answer any of that from memory."

var explainTool = tool("explain_self", "How you work, as the app really does it: what is kept and for how long, who can see it, what leaves the machine, what forgetting erases, and what removing, cancelling or sharing does.",
	`"topic":{"type":"string","enum":["start","kept","forgetting","actions","who_sees","leaves","sharing"],"description":"start: what you can do, for someone new; kept: what is stored; forgetting: what it erases and what stays; actions: what removing, ticking off, cancelling, rejecting or disconnecting does; who_sees: who can read it; leaves: which services get what; sharing: lists in the household"}`, `"topic"`)

const explainHead = "This is how the app works. Answer what they asked from it, briefly and in plain words, also what they may not like to hear. If it is not in here, say that you do not know.\n"

func days(d time.Duration) int { return int(d / (24 * time.Hour)) }

// explain tells how Daisy works. The code writes it, so that she cannot make it
// up. Change it along with what it describes; docs/safety.md says the same.
func (a *Assistant) explain(topic string) (string, error) {
	var lines []string
	switch topic {
	case "start":
		lines = a.explainStart()
	case "kept":
		lines = a.explainKept()
	case "forgetting":
		lines = a.explainForgetting()
	case "actions":
		lines = a.explainActions()
	case "who_sees":
		lines = a.explainWho()
	case "leaves":
		lines = a.explainLeaves()
	case "sharing":
		lines = a.explainSharing()
	default:
		return "", fmt.Errorf("no topic %q", topic)
	}
	return explainHead + "- " + strings.Join(lines, "\n- "), nil
}

func (a *Assistant) explainKept() []string {
	return []string{
		"Kept until the user has it forgotten: the whole chat; notes, also those dropped or replaced; events in the calendars 'own' and 'shared', old versions too; timers, also done and cancelled ones; list items, also done and removed ones; places; parcels, also those delivered; approvals and what was decided.",
		"Also kept: settings; the addresses and titles of web pages opened, and of mails their subject and folder (under Logs, Links); when the user got up or was still up; what Home Assistant reported, if it is set up; what each cleanup did, in numbers.",
		"Cards are cleared out some time after they expire. The panel keeps one thing at a time.",
		"The text of a mail is not stored as such. What was said about it in the chat is, and so is a draft that was put up for approval. Of watched accounts, a line per new mail waits for the next summary.",
		"Calendars elsewhere are only copied in memory, and read again after a restart.",
		fmt.Sprintf("Where the user is, if they tapped I'm here, is only in memory, for at most %d hours. A place they keep has its own position, and that is stored.", int(hereLasts.Hours())),
		"Passwords and links to accounts are in a separate encrypted file, not in backups, and never shown to you.",
		fmt.Sprintf("For its own working the app keeps the time zone, how far the user has read, which devices get notifications, and how often each service was used per day, for %d days.", store.UsageDays),
		"Backups hold the chat and all that is kept above, but no accounts and no devices. " + archive.Kept,
		"Secrets that the app recognises, such as keys and tokens, are taken out of the user's messages before they are saved. It cannot recognise a password in plain words.",
	}
}

func (a *Assistant) explainForgetting() []string {
	return []string{
		"It is done by asking for it in the chat. It cannot be undone, and is not possible after you read the web or mail in the same turn.",
		"The user can put an emoji on a reply. It is saved with the message, shown to you with their next message and to the tidy-up, and it never approves anything.",
		"Forgetting a message erases it, and what was made from it: notes, events, timers, cards, list items, places, parcels, approvals, and the record of pages opened for it. You also erase the reply to it.",
		"Forgetting a note or event erases all its versions, the message it came from and the reply to that. Forgetting a timer, card, list item, place or parcel also takes the message it came from, and that reply.",
		"Other messages that mention the same thing stay, unless they are found and forgotten too.",
		"It is erased from the database for good, and restoring a backup does not bring it back.",
		"But backup files made before still have the text in them, and nothing can be taken out of a backup. " + archive.Kept + " Copies kept elsewhere can last longer. Whoever can read those files can find it there.",
		"A list is kept of what was forgotten, by number and time only, without the content.",
		"It does not reach: settings; what is on shared lists, unless that item itself is forgotten, and then it is gone for everyone; a calendar or mailbox elsewhere; what a model provider or another service has kept; notifications already on a device; copies that others made of the files.",
	}
}

func (a *Assistant) explainActions() []string {
	return []string{
		fmt.Sprintf("Ticking off or removing a list item takes it out of view. It is under Done or removed on the page for %d days, and stays stored until it is forgotten.", days(closedLasts)),
		"Removing a place under Places erases it for good, like forgetting.",
		"Dropping or correcting a note, or cancelling an event in 'own' or 'shared', takes it out of view. The old version stays stored.",
		"Cancelling a timer stops it. It stays on record. So does a parcel that is no longer followed.",
		"Hiding a card only hides it.",
		fmt.Sprintf("Approving carries out exactly what the text says. Rejecting closes it. What nobody taps expires after %d hours. All stay on record under Logs, Approvals.", int(proposalLasts.Hours())),
		"Removing an account under Connections disconnects it and deletes its password here. What was said about it in the chat stays, and nothing changes in the account itself.",
		"The nightly cleanup changes notes and your own calendar entries, never the chat or the lists. Memory shows what it did.",
		"The empty page in the morning deletes nothing: scrolling up shows it all.",
	}
}

func (a *Assistant) explainWho() []string {
	out := []string{
		"The user, on every device where they are signed in to Tailscale as themselves. If the owner opened an address without sign-in, whoever can reach that gets the owner's Daisy.",
		"Whoever runs the machine can read everything stored on it, of everyone. Only the accounts are encrypted, and the key is on that machine too.",
		"The provider of the model sees what you are shown to answer with; see the topic leaves.",
	}
	if a.Shared == nil {
		return out
	}
	return append(out,
		"Others in the household have a Daisy of their own. Neither they nor their Daisy see this user's chat, notes, calendars, places, private lists or accounts, and you see nothing of theirs. Only shared lists are seen by all.",
		"The calendar named 'shared' is between you and this user. It is not shared with the household.",
		"The owner decides who is let in. Removing someone shuts them out and keeps their data, until the owner erases it. That includes the backups in the backup folder, but not copies elsewhere.")
}

func (a *Assistant) explainLeaves() []string {
	links := a.Connected()
	out := []string{"The model's provider gets the recent chat, the notes, what is in view of calendars, lists, timers and cards, and whatever you look up, mail and web pages included. If the model runs at home, that stays at home. This text does not say which it is; Services on the page shows its address."}
	for _, one := range []struct {
		on   bool
		text string
	}{
		{a.Web != nil && a.Web.CanSearch(), "Brave gets the words you search the web for."},
		{a.Web != nil && a.Web.CanFetch() && a.Web.FirecrawlURL == "", "Web sites you open get a request from this machine's internet address."},
		{a.Web != nil && a.Web.FirecrawlURL != "", "Firecrawl gets the addresses of pages you open."},
		{a.Data != nil, "Firecrawl Alexandria gets what data to find, and what you fill in for it."},
		{a.Flights != nil, "FlightByte gets numbers, dates and airports of flights, also of those in the calendar."},
		{a.Parcels != nil, a.parcelServices() + " gets the tracking numbers of parcels to follow, and the postcode and country they go to if given. It keeps them there, also when a parcel is stopped or forgotten here. You get a parcel's name and state."},
		{a.Trains != nil, "Transitous gets stations and times of trains."},
		{a.Places != nil, "Photon, the map, gets names of places and towns to find, the towns of coming events if a home town is set, and the position of I'm here to about a kilometre. It gets the exact one only when the user taps Keep this spot."},
		{a.Apple != nil, "Apple Maps is asked about a place, or the places in a guide, when the user imports one."},
		{a.Home != nil, "Home Assistant is only read."},
		{len(links.Outside) > 0 || links.Calendars != nil, "The user's calendar services are read, and get the changes made there."},
		{len(links.Documents) > 0, "Connected folders are listed over WebDAV. Names, sizes and dates of files go to the model when looked for; their contents are only read where the user switched that on. The text of PDF and plain text files that were added, downloaded or attached to mail can be read when asked; it is read on this machine, or by the user's parsing service if one is set up, which then gets the whole file and also reads office files and pictures; what you look at goes to the model. Only with the setting model_reads_files on, a file that cannot be read here is sent to the model whole, and secrets in it are not taken out. Files in a connected folder are only read where the user switched that on for it. A file can also be downloaded from an address the user wrote or a search gave, not after reading mail. A file added to the chat or downloaded is held in the folder for your own use, where it stays, or else in internal storage for a day, outside backups; you get its name, not its contents. Where the user allows it, such a file or a mail attachment can be saved in a folder after their tap; where the user gives more rights, files are also moved, renamed or deleted into a Trash folder, with full access without a tap and replacing files; forgetting does not remove a saved file."},
		{music.Has(links.Music, music.AssistantName), "Music Assistant, on the user's own network, gets what to search for and play, and passes searches on to their music services. The names of speakers, what is playing and what a search finds go to you, and so to the model's provider."},
		{music.Has(links.Music, music.PlexName), "The user's Plex server gets what to search for and play, and plex.tv is asked which players there are. The names of players, what is playing and what a search finds go to you, and so to the model's provider."},
		{len(links.Mail) > 0, "The mail servers are read, and get drafts and sorting that were approved or allowed. You cannot send mail."},
		{a.Notify != nil, "Notifications go through the push service of the phone or browser, encrypted."},
	} {
		if one.on {
			out = append(out, one.text)
		}
	}
	return out
}

func (a *Assistant) explainSharing() []string {
	if !a.CanShare() {
		return []string{"There is nobody else here to share with. The owner can let people in under People."}
	}
	return []string{
		"Only lists can be shared, and only as a whole with everyone in the household. 'todo' is always private.",
		"All that is on the list goes along, done and removed items too. Everyone can add, change, tick off, remove and forget, and sees who added and who closed an item.",
		"Nobody is notified of a change.",
		"Forgetting the message that put something on a shared list leaves the item. Removing or forgetting the item does so for everyone.",
		"There is no way to stop sharing a list. Items can be moved to a private list, which takes them away from the others.",
		"Shared lists have backups of their own. They stay when a person is removed.",
	}
}
