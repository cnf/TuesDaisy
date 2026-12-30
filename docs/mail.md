# Mail

Daisy can read your mail and tell you about it. She cannot send, answer, move, mark or
delete anything: the program has no code for it. It works with Gmail, Zoho, iCloud and others that
offer IMAP.

## Set it up

Each account goes in the [configuration file](configuration.md#configuration-file):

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
  `brief` she also looks for the morning brief, and may do so in a check that you had her set.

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

Such a password opens the **whole mailbox**, and may be able to send. That Daisy only reads, and
only these folders, is up to the program. Guard it like your own password, and revoke it at your
provider to take it back.

## What to expect

- Ask "anything new?", "what did Lena write?" or "find the mail about the boiler".
- She looks back a week unless you ask for more, and sees 20 mails at a time.
- Mail stays unread for you. Attachments are named, not opened. Pictures are not loaded.
- Of links in formatted mail she sees only the site.

## Safety

Anyone can send you mail, so a mail could try to give her orders. After she has looked at mail,
until your next message:

- **No web.** Searching and opening pages are off, as they could carry out what your mail says.
  She cannot set a check either, which could do so later. Ask for it in a new message.
- **Your tap** is needed for every change to notes and calendars, whatever `ask` says.

What she reads goes to **your model's provider**. The mail itself is not kept, but her answers about
it are in the log. **Links** lists the subject and folder of each mail she opened.
