---
layout: default
lang: en
title: 7DaysPoll User Guide
---
# 7DaysPoll User Guide

English \| [日本語](../ja/)

7DaysPoll is a Discord bot for creating scheduling polls.

- [Basics](#basics)
- [FAQ](#faq)
- [Using slash commands](#commands)
- [Permissions](#permissions)

---

## Basics {#basics}

### Add the bot to your server {#add-bot}

Open the [invite link](https://discord.com/api/oauth2/authorize?client_id=1200049972129837107&permissions=580550729485376&scope=bot), choose a server, and grant the [required bot permissions](#bot-permissions).

### Create a poll {#create-poll}

1. Long-press or right-click any message in the channel where you want to post the poll.
2. Choose `Apps` → `Create Poll`.
3. Fill in the title, first date option, how long the poll stays open, and other fields in the form, then submit it. Leave everything blank to use 7 days starting from today. Unless your Discord language is Japanese, dates and times are in [UTC](#timezone-and-language).
4. Let participants know about the poll. The bot does not mention anyone.

{% include create-poll-diagram.html %}

Submitting creates both a poll and a server event. Until the poll closes, the event is scheduled for the last date option. Do not remove "(🗳️Voting)" from the event name—the bot uses it to track the event.

### Vote {#vote}

Select every day you can make it, then press `Vote`.

### How the date is decided {#date-decided}

If the poll stays open for 2 days or more, the bot posts a reminder in the channel 1 day before it closes. Once it closes, the bot moves the event to the day with the most votes and announces it in the channel. You can also check the final date in your server's Events list.

- If multiple days tie, the earliest one wins.
- If the top-voted day has already passed by the time the poll closes, [no date is decided](#date-not-decided).

---

## FAQ {#faq}

- [How do I fix a mistake in a poll?](#recreate-poll)
- [Can I choose any dates I want?](#custom-dates)
- [Why are the times off, or why is the bot posting in Japanese?](#timezone-and-language)
- [How do I see who voted?](#view-voters)
- [How do I end a poll early?](#end-poll-early)
- [Why did my poll close early?](#closed-early)
- [Why wasn't a date decided?](#date-not-decided)
- [How do I edit an event?](#edit-event)
- [How do I cancel an event?](#cancel-event)
- [Why can't I run a command or menu action?](#cannot-use)

### How do I fix a mistake in a poll? {#recreate-poll}

You can't change a poll's date options, title, or how long it stays open after creating it, so [cancel the event](#cancel-event) and create a new poll. You can still change the time, location, or description by [editing the event](#edit-event).

### Can I choose any dates I want? {#custom-dates}

You can choose up to 7 consecutive days.

### Why are the times off, or why is the bot posting in Japanese? {#timezone-and-language}

It depends on the Discord language of the person who created the poll. If it's Japanese, the bot uses Japan time and posts in Japanese. Otherwise, it uses UTC and posts in English, so enter dates and times in UTC. To switch, change your Discord language before creating the poll. Discord shows event times in each viewer's local time zone. If an event's time is wrong, change your language if needed, then [edit the event](#edit-event) after the poll closes.

### How do I see who voted? {#view-voters}

Long-press or right-click the poll message and choose `Apps` → `View Voters`. You'll see how many people voted and their names. No one else can see the list.

### How do I end a poll early? {#end-poll-early}

Long-press or right-click the poll message and choose `Apps` → `End Poll`. The date is decided right away. You can't reopen a poll once it has ended.

If you created the poll, an `Edit event` button is added to the "The poll has been ended." message a little later. It appears once the bot has finished updating the event with the date, which can take up to about a minute. Press it to go straight to [editing the event](#edit-event). The button also appears when you end the poll with the `/poll-end` command. There's no button if the event has already started or there's no event.

### Why did my poll close early? {#closed-early}

A poll closes no later than the event's start time on the last date option. If you omit the start time, that's 00:00 on that day. To keep voting open longer, create a new poll with different settings:

- Set a later first date option
- Increase the number of date options
- Set a later event start time

### Why wasn't a date decided? {#date-not-decided}

Common causes:

- Nobody voted
- The top-voted day has already passed
- "(🗳️Voting)" was removed from the event name
- The bot is missing [required permissions](#bot-permissions)

The event stays on the last date option. Before it starts, either [edit the event](#edit-event) to set a date and time, or [cancel it](#cancel-event). If it has already started, create a new poll.

### How do I edit an event? {#edit-event}

Long-press or right-click a poll message you created, choose `Apps` → `Edit Event`, update the date and time, voice channel location, or description, and submit. You can edit an event until it starts. If you [end a poll early](#end-poll-early), you can also edit the event the same way with the `Edit event` button that appears afterward.

- To set a text location such as a restaurant name, use the [`/poll-edit` command](#manage-commands).
- If you can't select a voice channel, ask a server admin to grant the [extra voice channel permissions](#voice-permissions).
- Wait until the poll closes before changing the date. If you change it while voting is still open, the event moves to the most-voted day when the poll closes.
- Edits are not announced in the channel, so let participants know yourself.

### How do I cancel an event? {#cancel-event}

Long-press or right-click a poll message you created, choose `Apps` → `Cancel Event`, and press `Delete`. This cannot be undone. The bot announces the cancellation in the channel.

- Canceling while the poll is open deletes both the poll and the event.
- Canceling after the poll has ended deletes only the event; the poll and its results remain.

### Why can't I run a command or menu action? {#cannot-use}

- The bot doesn't work in direct messages.
- Only [certain people](#who-can-act) can end, cancel, or edit.
- If the menu items or commands don't appear, ask a server admin to check your `Use Application Commands` permission.
- If actions keep failing, ask a server admin to check the [bot's permissions](#bot-permissions).

---

## Using slash commands {#commands}

### Creating a poll {#create-command}

```
/poll title:Team meetup start-date:05/15 days:5 start-time:19:00 end-time:21:00
```

| `/poll` option | Description | Default |
|---|---|---|
| `title` | Poll title | Poll |
| `start-date` | First date option (`MM/DD`, two digits each, e.g. `05/15`) | Today |
| `days` | Number of date options (`2`–`7`) | 7 |
| `duration` | Days the poll stays open (`1`–`32`) | 3 |
| `start-time` | Event start time (`HH:MM`, e.g. `19:00`) | 00:00 |
| `end-time` | Event end time (`HH:MM`, e.g. `21:00`) | 23:59 |

If `start-date` has already passed this year, it is treated as next year. If it isn't an existing date written as `MM/DD` (e.g. `05-15` or `06/31`), no poll is created and only you see why.

### Other commands {#manage-commands}

Run these in the channel where the poll was posted. For `message`, pick a poll from the suggestions or paste the poll message's link or ID.

- `/poll-voters`: Shows how many people voted and their names.
- `/poll-end`: Ends a poll early. It cannot be reopened.
- `/poll-cancel`: Cancels the event. If the poll is still open, the poll is deleted too. This cannot be undone.
- `/poll-edit`: Edits the event. Add only the options you want to change. Use `location` for a text location such as a restaurant name. The [same notes as the menu](#edit-event) apply, including when to change the date.

```
/poll-edit message:<poll-message-link> location:Coffee shop
```

---

## Permissions {#permissions}

### Required bot permissions {#bot-permissions}

These are set automatically when you add the bot using the [invite link](https://discord.com/api/oauth2/authorize?client_id=1200049972129837107&permissions=580550729485376&scope=bot). If your server restricts permissions, grant them to the bot.

Permissions needed in the poll's channel:

- `View Channel`
- `Send Messages and Create Posts`
- `Read Message History`
- `Create Polls`
- `Embed Links`

Server-wide permissions:

- `Create Events`
- `Manage Events`

### Extra permissions for voice channels {#voice-permissions}

The invite link does not include `Connect`. In any voice channel you want to use as an event location, grant the bot `View Channel` and `Connect`. The person editing the event needs the same permissions.

### Who can do what {#who-can-act}

- Create a poll or see who voted: Anyone with the `Use Application Commands` permission
- Edit or cancel an event: The poll's creator
- End a poll early: The poll's creator, or anyone with the `Manage Messages` permission
