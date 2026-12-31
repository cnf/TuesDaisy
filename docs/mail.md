# Mail

Daisy can read your mail and tell you about it. If you allow it she can also
[sort it](#let-her-sort-it) and [write drafts](#let-her-write-drafts). She cannot send or delete
anything: the program has no code for it. It works with Gmail, Zoho, iCloud and others that offer IMAP.

## Set it up

Open **☰ Connections** and tap **Add mail**. Pick your provider, enter your address and an
[app password](#passwords), and tap **Connect**. Daisy signs in and shows your folders. Then choose:

- **Folders:** the only ones she opens.
- **What it is for:** optional, and tells her what the account is for.
- **When she looks:** only when you ask, for the morning brief as well, or
  [all day](#let-her-watch-for-new-mail).
- **What she may do:** only read, unless you let her [sort and write drafts](#let-her-sort-it).

It works at once. **Change** and **Remove** are in the same place. Removing an account also calls off what waits for
your tap there. The password is kept [encrypted](configuration.md#the-key-file), and is asked for again if you
change the server or address.

### In the configuration file

This is the old way, and will go away. **Move here** on the page takes such an account over, and says what you can
delete after that. Each account goes in the [configuration file](configuration.md#configuration-file):

    [mail.personal]
    server = "imap.gmail.com"
    user = "me@gmail.com"
    password_env = "TUESDAISY_GMAIL_PASSWORD"
    folders = ["INBOX"]
    for = "my personal mail"
    check = "brief"

- **`password_env`** names the variable that holds the password, never the password itself.
- **`folders`** are the only ones she opens. Without it that is `INBOX`. If a name is wrong, she
  tells you which there are.
- **`for`** is optional and tells her what the account is for.
- **`check`** is `asked` if you leave it out: she looks only when you ask in the chat. With
  `brief` she also looks for the morning brief, and may do so in a check that you had her set. With
  `new` she does that and also [watches for new mail](#let-her-watch-for-new-mail).

### Passwords

Most providers want an **app password**, made for one program:

- **Gmail:** turn on 2-Step Verification, then make one at
  [myaccount.google.com/apppasswords](https://myaccount.google.com/apppasswords). Enter it
  without the spaces. Google advises against them where there is another way, and revokes them when
  you change your Google password.
- **Zoho:** turn on **IMAP Access** in the settings of the mail account, which also show the right
  server: `imap.zoho.com`, `imappro.zoho.com` or one for your region. With two-factor
  authentication on, make an application-specific password. New free accounts have no IMAP.
- **iCloud:** the server is `imap.mail.me.com`. Make an
  [app-specific password](calendars.md#an-apple-calendar) as for a calendar.

Such a password opens the **whole mailbox**, and may be able to send. That Daisy keeps to
these folders, and to reading, sorting and drafts, is up to the program. Guard it like your own password, and revoke it at your
provider to take it back.

## What to expect

- Ask "anything new?", "what did Lena write?" or "find the mail about the boiler".
- She looks back a week unless you ask for more, and sees 20 mails at a time.
- Mail stays unread for you. Attachments are named, not opened. Pictures are not loaded.
- Of links in formatted mail she sees only the site.

## Let her watch for new mail

If she may look all day (`check = "new"` in the file) she does so every 10 minutes while you are awake:

- **Pressing** mail gets you a message at once.
- **The rest** comes in a summary at 14:00 and 19:00. Newsletters and the like are only counted. If
  there is nothing worth a line, there is no summary.
- **While you sleep** nothing comes. That lasts from your usual bedtime until the morning brief,
  which looks at the mail of the night. If you write to her at night you count as awake.

Tell her how you want it, and she keeps it as a setting:

- "That was not pressing" or "always tell me at once when Lena writes" changes what is pressing.
- "Mail summary at 12, 5 and 9" changes the times, "no mail summary" turns it off.

Good to know:

- **It starts from now:** mail that was there before is left alone, and so is mail you have read.
- **Only the inbox** is watched, if it is in `folders`; otherwise all folders there.
- **Each batch of new mail** is one request to `TUESDAISY_CLEANUP_MODEL`, with the start of each mail
  and Daisy's notes. No new mail, no request. That model has no tools, so a mail can at worst get
  itself judged wrongly.
- **If a router** picks models by the opening words, these are "You sort new mail for the user of a
  personal assistant." If the model fails three times, the mail goes in the summary.
- **What waits for a summary** is kept until then: the sender, the subject and a line about it.

## Let her sort it

Allow it under **☰ Connections**. In the configuration file that is:

    access = "write"
    ask = "smart"

She can add a label (Gmail) or take one off, move mail to another folder, archive it, star it, and
mark it as read or unread. Ask "label these as Receipts" or "archive the newsletters".

- **Every change waits for your tap,** and shows each mail it is about. One tap does up to 30.
- **`ask`** is `always` if you leave it out. With `smart` or `never`, adding a label that you already
  have is done at once and listed under **Approvals**, also when she looks at mail on her own.
  All the rest still waits, as she has to read mail to sort it, and a mail could give her orders.
- **Trash, spam and the service's other own folders** are out of bounds, both ways.
- **Labels** work at Gmail only. Elsewhere a mail is in one folder, so she can move it.
- **To take a label off,** its folder must be in `folders`.
- **To undo** something, look under **Approvals** for what was done and where the mail came from.

## Let her write drafts

This needs the same permission. Ask "write a reply to Lena that eight is fine" or "draft a mail to
the plumber about the boiler".

- **You see the whole draft first,** with everyone it is addressed to. It always waits for your tap,
  whatever `ask` says. Check the addresses: a sender can have replies go elsewhere.
- **Then it is in your drafts folder.** Change it and send it from your own mail program. She cannot
  send it.
- **For another version,** ask again. She cannot change or delete a saved draft, so remove the old one
  yourself.
- **A reply** goes to the sender. Say "reply to all" to include everyone else the mail went to. Your own
  address is left out if it is the `user` of the account; an alias is not.
- **Quotes:** ask for the mail quoted below your reply, or for an answer point by point. The program
  checks that each quote is in the mail, word for word.
- **Files from other mails:** "send Tom the bill that Lena mailed me" puts a copy of that attachment in the
  draft. You see its name, size and which mail it is from. It works within one account, for up to 10
  files of about 11 MB together. Daisy does not see what is in them. If you move or archive that mail
  before you approve, ask again.
- **Plain text only.** Files of your own you add in your mail program.
- **Without an address** the draft is addressed to nobody, and you fill that in.
- **At Gmail** the folder must be shown to mail programs: **Show in IMAP** next to Drafts, under Labels
  in the settings.

## Safety

Anyone can send you mail, so a mail could try to give her orders. After she has looked at mail,
until your next message:

- **No web.** Searching and opening pages are off, as they could carry out what your mail says.
  She cannot set a check either, which could do so later. Ask for it in a new message.
- **Your tap** is needed for every change to notes and calendars, whatever `ask` says there.

What she reads goes to **your model's provider**. The mail itself is not kept, but her answers about
it are in the log, and what a draft quotes stays under **Approvals**. **Links** lists the subject and folder of each mail she opened.
