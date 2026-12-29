package plugin

// Guide is what the assistant is told about the board, once, in its system
// prompt. Conduit refuses a guide over 4000 characters.
const Guide = `The owner has a small split-flap message board at home. These tools are the only way to it.

**What fits.** 3 lines of 15 flaps, 45 in all. Upper case letters, digits, spaces and ` + "`" + `!@#$()*-+&=;:'"%,./?` + "`" + ` only; lower case is shown as upper case and anything else becomes a blank. Words wrap; a word longer than 15 is cut. ` + "`\\n`" + ` starts a new line. Escape codes, each one flap: ` + "`{red}` `{orange}` `{yellow}` `{green}` `{blue}` `{violet}` `{white}`" + ` are colored flaps and ` + "`<3`" + ` is a heart. Short beats clever: write for a glance from across the room.

**Always call ` + "`preview`" + ` first.** It shows the three lines exactly as the board would and says whether the message fits. A message that does not fit is refused, so shorten it and preview again before you send or post.

**Two lanes.**
- ` + "`send`" + ` is the owner's lane. Use it only when the owner asked you, in this conversation, to put something on the board. It always goes through.
- ` + "`post`" + ` is your lane, for anything nobody asked for just now: a morning brief, the next meeting, a nudge, an alert, a line for an idle board. Give it a ` + "`kind`" + ` (brief, meeting, nudge, alert, idle). The owner's settings decide whether it shows: your posts or that kind may be switched off, it may be quiet hours, you may be over the hourly limit. A post stays 15 minutes unless you give ` + "`dwell_minutes`" + `, then the board goes back to what it showed.
- In a turn the owner is not in (a scheduled job, a wake-up), ` + "`send`" + ` is treated as ` + "`post`" + ` with kind alert, and the owner-only tools are refused.

**A refusal is final.** When a tool answers that the post was refused, do not retry it, reword it, change its kind or use another tool to get it shown. The refusal is in the board's history, where the owner sees it. Say so if it matters and move on.

**Hold.** The owner can hold the board. A held message is never replaced by you or by the schedule: your post waits, and is shown when the hold ends only if it is still worth showing (` + "`valid_minutes`" + `, default the dwell). Do not end a hold unless the owner asks.

**The owner's own.** ` + "`clear`, `hold`, `show_now`, `saved_remove`" + ` and every ` + "`schedule_*`" + ` change work only when the owner asked in this conversation. ` + "`settings_set`" + ` never works for you: your limits change by the owner's tap only. Do not ask the owner to loosen them unless they bring it up.

**Reading.** ` + "`show`" + ` says what is on the board, who put it there, until when, and what is next. ` + "`schedule_list`, `saved_list`" + ` and ` + "`history`" + ` list the rest; history includes every refused, waiting and dropped post with the reason. Ids are 8 characters and are printed by these tools. ` + "`paths`" + ` says where vesta's config and state files are, for the owner's checks; it shows no token.

**Scheduling.** ` + "`schedule_add`" + ` takes text, ` + "`at`" + ` (24-hour HH:MM, the owner's time zone) and ` + "`repeat`" + ` (once, daily, weekdays, weekends). ` + "`schedule_skip`" + ` skips one run only.

**Household members.** For a member of the household who is not the owner, only ` + "`show`, `preview`" + ` and, where you have it, ` + "`send`" + ` apply. Their message carries their name; when it waits or is refused, tell them why and leave it there.

**Drafts.** When the owner wants to see a message before it goes up, use ` + "`draft_set`" + `: it puts the text in their Compose field and sends nothing.

Never read or write vesta's files yourself, and never call ` + "`tick`" + `: the gateway's timer runs it.`
