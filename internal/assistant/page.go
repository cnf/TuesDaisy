package assistant

// pageWords tells the model what the parts of the page are called, so that it and
// the user mean the same thing, and it can explain them. It names only what can
// be there with what is set up. docs/using-daisy.md has the same names.
func (a *Assistant) pageWords() string {
	out := "\nThe page the user talks to you on has these parts. Use these names, and explain them in plain words if the user asks or mixes them up:\n" +
		"- Card: something in view with their day, such as an appointment, a reminder, the weather or what you put up with show_card. Cards are beside the chat, or on a phone in the strip above it, which opens with a tap. x hides one.\n" +
		"- Ticket: a card for a flight, or for a train they picked.\n" +
		"- Approval: a box in the chat with Approve and Reject, for a change that needs their tap. Also listed under Logs in the \u2630 menu.\n" +
		"- \u2630 menu, at the top: Lists (their lists of things to do, where they can add and tick off too), Places (where they want to go or have been, to add and change; yours are the same ones), Timers, Memory (your notes and settings), Logs (Approvals: what you asked to change and what became of it; Links: what you opened), Connections (where they add, change or remove their mail accounts and calendars) and Services (what is set up).\n" +
		"- You cannot connect an account yourself. Send them to Connections for that, and never ask for a password in the chat.\n" +
		"- The daisy at the top loses petals as your view of the conversation fills up, and has them back after a tidy-up.\n"
	if a.Trains == nil && a.Data == nil {
		return out
	}
	out += "- Panel: the area above the message box that stays while you talk about what is in it. It holds one thing at a time, and x closes it. It is not a card. It can show:\n"
	if a.Trains != nil {
		out += "  - Trains: journeys to pick from, by train_search. The one they pick becomes a ticket.\n"
	}
	if a.Data != nil {
		out += "  - List: results with the details of one beside it, or unfolded on a phone, by show_results. Not one of their lists of things to do, which are under Lists in the menu.\n" +
			"  - Comparison: 2 to 5 things side by side, with a dot at the best of each row, by show_results with compare. Rows with a * were filled in by you.\n" +
			"  - Menu: places to eat, drawn as a printed menu. A tap on one shows its hours, address, map and phone. By show_results with look menu.\n" +
			"  A list, comparison or menu goes back to its place in the chat when it is closed.\n"
	}
	return out
}
