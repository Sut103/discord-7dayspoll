![linkedin_banner_image_1](https://github.com/Sut103/7DaysPoll-for-Discord/assets/18696845/df4b8411-1915-4d1b-81a2-381c2d8e5324)

English | [日本語](README.ja.md)

# discord-7dayspoll

## Overview
7DaysPoll is a Discord Bot that helps you organize events by creating polls with multiple date options. It allows users to vote on their preferred dates, making it easier to find the best time for everyone.

The bot can create polls with 2-7 potential dates starting from a specified date.

<img width="464" height="704" alt="Example of a native Discord poll created by /poll, with a linked scheduled event" src="https://github.com/user-attachments/assets/c053cf6f-0879-42d2-81fe-e8a66b7191c5" />


## Features
- Create polls with 2-7 consecutive date options
- Create a poll from the message menu, without typing a slash command
- Customize the starting date
- Add a title to your poll
- Uses Discord's built-in poll feature for easy voting (multiple answers allowed)
- Customizable poll duration (1-32 days)
- Automatically creates a guild scheduled event linked to the poll
- View how many members voted in a poll and who they are
- End a poll early, before its duration is up
- Post a reminder in the channel one day before a poll ends
- Set the linked event's date and time to the most-voted day after the poll ends, and announce it in the channel
- Cancel an event: delete the poll and its event, or delete only the linked event after the poll ends, and announce it in the channel
- Edit the linked event's description, location (a voice channel or text), and date and time

## How to use 7DaysPoll on your Discord server

### Adding the Bot to Your Server
Use this invitation link to add the bot to your Discord server:
https://discord.com/api/oauth2/authorize?client_id=1200049972129837107&permissions=580550729485376&scope=bot

### Commands
The bot supports the following slash commands:

- `/poll` - Creates a poll with 7 days starting from today, using Discord's built-in poll feature
- `/poll title:[Your Title]` - Creates a poll with a custom title
- `/poll start-date:MM/DD` - Creates a poll starting from the specified date
- `/poll days:[2-7]` - Creates a poll with the specified number of days (between 2 and 7)
- `/poll duration:[1-32]` - Sets how many days the poll stays open (default is 3)
- `/poll start-time:HH:MM end-time:HH:MM` - Sets the start and end times of the event created for the poll, on the final candidate day (defaults: start 00:00, end 23:59)

You can combine these parameters as needed:
- `/poll title:Game Night start-date:05/15 days:5 duration:7` - Creates a poll titled "Game Night" with 5 days starting from May 15th, open for 7 days
- `/poll days:3 start-time:19:00 end-time:21:00` - Creates a poll with 3 days whose event runs from 19:00 to 21:00 on the final day

`start-time` and `end-time` are interpreted in the time zone matching your Discord language setting: Asia/Tokyo for Japanese and UTC for every other language. The start must be before the end, and a range that crosses midnight is not accepted. Invalid times are rejected with a message only you can see, and no poll is created.

### Creating a poll from a message
You can also create a poll and its linked event without typing a slash command:

- Right-click (long-press on mobile) any message in a server and choose **Apps → Create Poll** — a form opens with five optional fields. Submitting it posts the poll publicly in the channel you ran it from and creates the linked scheduled event, the same as `/poll` with the same values

The message only serves as the place to open the menu: its content and other details are not used, the form always opens empty, and the poll is not posted as a reply to it. Like the other commands, `Create Poll` works only in servers.

A field left blank, or containing only spaces, uses the default. Spaces before and after a value are ignored.

- **Poll title** - Up to 300 characters. Defaults to the same title as `/poll`, in your Discord language
- **First date option** - `MM/DD`, with a two-digit month and day. A date earlier than today is treated as next year's. A date that does not exist in the current year is rejected, as is `02/29` when moving it to next year would change the date. Defaults to today
- **Number of date options** - A whole number from 2 to 7, in half-width digits. Defaults to 7
- **Days the poll stays open** - A whole number from 1 to 32, in half-width digits. Defaults to 3
- **Event start and end time** - The start and end times of the event on the final candidate day, in one of the forms `HH:MM-HH:MM` (both), `HH:MM-` (start only), or `-HH:MM` (end only). Times use the 24-hour format; the hour may be a single digit, and the minutes take two digits. Spaces around `-` are allowed. A time you leave out uses its default (start 00:00:00, end 23:59:59)

Dates and times are interpreted in the same time zone as `/poll`: Asia/Tokyo for Japanese and UTC for every other language. The start must be before the end, including when one of them is a default, so a range that crosses midnight is not accepted.

If any value is invalid, it is not replaced with a default or adjusted to fit the range, and no poll or event is created. Only you see a message that lists every invalid field at once with its reason and correct format, along with the values you submitted and a **Reopen form** button. The button reopens the form filled in with those values, so you can fix them and submit again. If the poll cannot be posted, the public message shows that it was not created, and only you get the same kind of message to submit again. The button keeps working until a submission from the reopened form posts the poll or brings a new message with the button; the earlier message's button is then disabled. If your input cannot be restored, choose **Create Poll** again.

### Viewing the voters of a poll
To see how many members voted in a poll and who they are, whether or not the poll has ended, either:

- Right-click (long-press on mobile) the poll message and choose **Apps → View Voters**
- Run `/poll-voters message:[link or ID]` — start typing and this bot's polls in the current channel are offered as suggestions, whoever created them and whether or not they have ended

The list shows the poll's title, a link to the poll message, the number of voters, and the name of every voter. Only you can see it, and it never notifies anyone. Anyone who can run the command sees the same list, not only the poll's creator.

A voter who chose several options is counted and listed once, and different voters with the same name are listed separately. The list reflects the votes at the time you run the command, without showing who chose which option. Voters are listed by their display name in the server; if none is set or it cannot be retrieved, for example because the voter left the server, by the display name of their account or else their username. A list too long for one message continues in further messages that only you can see. The more voters there are, the longer the list takes to appear.

If the voters cannot all be retrieved, no list is shown and a message only you can see says so. Only polls created by this bot can be used, and `/poll-voters` only accepts a message in the channel you run it from.

### Ending a poll early
A poll normally closes when its duration runs out. To close it sooner, either:

- Right-click (long-press on mobile) the poll message and choose **Apps → End Poll**
- Run `/poll-end message:[link or ID]` — start typing and this bot's unfinished polls in the current channel are offered as suggestions, so you rarely need to paste anything

Only the member who created the poll, or a member with the "Manage Messages" permission, can end it. `/poll-end` only accepts a message in the channel you run it from.

### Reminder before a poll ends
One day (24 hours) before a poll ends, the bot replies to the poll in its channel with a reminder that shows the poll's title and when the poll ends. The reminder is posted within an hour of that point, and the end date and time are shown in each viewer's own time zone. It is written in Japanese if the poll's creator uses Discord in Japanese, and in English otherwise. The reminder never notifies anyone through mentions.

Each poll gets one reminder. If it cannot be posted on time (for example, because the bot was offline or cannot send messages in the channel), it is posted within an hour of the bot being able to post again, as long as the poll is still open. To post it, the bot needs the **View Channel**, **Send Messages**, and **Read Message History** permissions in the poll's channel, all of which the invitation link above includes.

No reminder is posted in the following cases:

- The poll is open for 24 hours or less, either because its duration is 1 day or because it was shortened to end before an event that starts soon
- The poll has already ended, for example because it was ended early, or was canceled
- The poll has no linked event, the linked event has already started, or the voting prefix ("(🗳️Voting)" or "(🗳️投票期間中)") or the link to the poll was removed from the event

### After a poll ends
When a poll ends, whether its duration runs out or it is ended early, the bot sets the date and time of the linked scheduled event to match the results. It moves the event to the day with the most votes, keeping the event's start and end times, and removes the voting prefix ("(🗳️Voting)" or "(🗳️投票期間中)") from the event's name. If the start time on that day has already passed, the event starts one minute after it is set. If several days tie for the most votes, the earliest of them that has not passed yet is chosen. If the bot was offline when the poll ended, it sets the event the next time it starts.

When the bot sets an event's date and time, it posts an announcement in the poll's channel. The announcement is one sentence giving the event's name, with the voting prefix removed, and its start date and time, shown in each viewer's own time zone and language. If several events were set, the single announcement has one sentence for each of them. It is written in Japanese if the poll's creator uses Discord in Japanese, and in English otherwise. The announcement never notifies anyone through mentions. If it cannot be posted (for example, because the bot cannot send messages in the channel), the event's new date and time still stand.

No announcement is posted when the bot does not set the event's date and time: for example, when the poll got no votes for any date, when every most-voted day has already passed, or when the event has already started. In some of these cases, the bot still removes the voting prefix from the event's name.

### Canceling an event
To cancel an event by deleting its poll together with the linked event, or by deleting only the linked event after the poll has ended, either:

- Right-click (long-press on mobile) the poll message and choose **Apps → Cancel Event**
- Run `/poll-cancel message:[link or ID]` — start typing and the polls you created in the current channel that you can cancel are offered as suggestions: unfinished polls, and ended polls that still have a linked event

While the poll is still open, pressing the confirmation button deletes the poll message, the linked scheduled event, and the message that links to the event. If the poll ends while the confirmation is open, pressing the confirmation button deletes nothing.

After the poll has ended, pressing the confirmation button deletes only the linked scheduled event and the message that links to the event; the poll message and its results remain. If the ended poll has no linked event, nothing is deleted.

If a linked event cannot be deleted, the message that links to that event remains so that the event can still be reached from the channel, and the reply asks you to delete the event manually. The same applies when, before the poll ends, the linked event cannot be looked up after the poll message is deleted. If you cancel again after the poll has ended and the event is deleted, the remaining message is deleted too.

Whenever the confirmation button deletes the poll message or a linked event, the bot posts an announcement in the poll's channel. It names the poll's title, when the poll was posted, and the member who canceled it. Before the poll ends, it also says the poll was withdrawn; after the poll has ended, it links to the poll message, which remains with its results. If the poll message was deleted but no linked event was, the announcement only says the poll was withdrawn. The announcement never notifies anyone through mentions. If it cannot be posted (for example, because the bot cannot send messages in the channel), the deletion still stands and the reply to the member who canceled says the announcement was not posted.

Only the member who created the poll can cancel its event. Unlike ending a poll, the "Manage Messages" permission does not allow canceling someone else's event. `/poll-cancel` only accepts a message in the channel you run it from.

### Editing an event
To change the description, location, or date and time of the event linked to a poll, either:

- Right-click (long-press on mobile) the poll message and choose **Apps → Edit Event** — a form opens with five optional fields, in this order: date (`MM/DD`), start time (`HH:MM`), end time (`HH:MM`), voice channel, and description, filled in with the event's current values (the end time is empty if none is set). Times use the 24-hour format. Fields you leave blank or unchanged keep their current values, so if you change only some of the date and times, the rest keep their current values. The voice channel field offers only voice channels and shows the event's current voice channel when you can view and connect to it; otherwise it starts unselected. If the current location is text, the field's description shows it and says that it can be changed with `/poll-edit`; otherwise the description only says that a text location can be set or changed with `/poll-edit`. Choosing a voice channel changes the location to that channel. The form cannot set or change a text location, and the location is not cleared by deselecting the voice channel
- Run `/poll-edit message:[link or ID]` with any of `description:[text]`, `location:[text]`, `voice-channel:[voice channel]`, `date:[MM/DD]`, `start-time:[HH:MM]`, and `end-time:[HH:MM]` — start typing in `message` and the polls you created in the current channel whose linked event has not started yet (scheduled) are offered as suggestions, whether or not the poll has ended. Omitted options keep their current values

The location can be either a voice channel (`voice-channel`, or the form's voice channel field) or any text (`location`, up to 100 characters), but not both at once. Set or change a text location with `/poll-edit`. You can switch between the two, or change to another voice channel or text, at any time. A text location needs an end time, so for an event without one, specify an end time as well. The description keeps the link to the poll message as its last line, and together with that link it must fit within Discord's 1,000-character limit. Blank or space-only values are rejected, and the description, location, and end time cannot be cleared.

A voice channel you specify must be one in this server that you can view and connect to. The bot also needs the **View Channel** and **Connect** permissions in that voice channel, and keeps needing them while the event is held there: to correct the event after the poll ends, to edit it again, and to cancel it. The invitation link above does not include **Connect**, so grant it to the bot in the voice channel (or the server) if needed. If you can no longer view or connect to the event's voice channel, change the location to edit the event.

Only the member who created the poll can edit its event, and only while the event has not started yet (scheduled), whether or not the poll has ended. The items that were changed are listed in a message only you can see. Invalid input is rejected and the event is left unchanged. Only you see a message that lists every problem with the input at once, along with the values you submitted and a **Reopen form** button; the same message is shown when the event cannot be updated for a temporary reason. The button reopens the form filled in with those values, so you can fix them and submit again; a voice channel you can no longer view or connect to is left unselected. The fields are still compared with the values shown when you first opened the form, and only those you changed from them are updated. The button keeps working until a submission from the reopened form updates the event or brings a new message with the button; the earlier message's button is then disabled. If your input cannot be restored, choose **Edit Event** again. Times are interpreted on the event date, so a range that crosses midnight is not accepted. The start must be before the end and in the future. Dates and times are interpreted in the time zone matching your Discord language setting: Asia/Tokyo for Japanese and UTC for every other language. If you do not specify a date, the event stays on its current day. The event's title is not changed. `/poll-edit` only accepts a message in the channel you run it from.

## Development Environment

### Prerequisites
- [Visual Studio Code](https://code.visualstudio.com/)
- [Docker](https://www.docker.com/)
- [VS Code Remote - Containers extension](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers)

### Setting Up the Development Environment
1. Clone the repository:
   ```
   git clone https://github.com/Sut103/discord-7dayspoll.git
   cd discord-7dayspoll
   ```

2. Create a `.env` file in the root directory with your Discord bot token:
   ```
   DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

3. Open the project in VS Code. Once opened, open the Command Palette and select "Remote-Containers: Reopen in Container" to reopen the project inside the container.

4. Once inside the container, you can run the bot:
   ```
   cd app
   go run .
   ```

## Running Tests

Run the test suite locally:

```bash
cd app
go build -v ./...
go test ./...
```

CI runs the build and the tests automatically on every pull request and on every push to `main`. As an extra guard, the CI test step adds `-race` (see `.github/workflows/test.yml`).

## Building with Docker

To build the Docker image:

```bash
docker build -t discord-7dayspoll .
```

The binary in the image is built for the amd64 architecture (`GOARCH=amd64` in the `Dockerfile`), so the image runs on amd64 hosts.

## Self-Hosting

### Using Docker

1. Create a `.env` file with your Discord bot token:
   ```
   DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

2. Run the Docker container:
   ```bash
   docker run --env-file .env discord-7dayspoll
   ```

### Manual Deployment

1. Ensure you have Go 1.27.4 or later installed
2. Clone the repository:
   ```bash
   git clone https://github.com/Sut103/discord-7dayspoll.git
   cd discord-7dayspoll/app
   ```

3. Set your Discord bot token:
   ```bash
   export DISCORD_BOT_TOKEN=your_discord_bot_token_here
   ```

4. Run the application:
   ```bash
   go run .
   ```
