![7DaysPoll](https://github.com/Sut103/7DaysPoll-for-Discord/assets/18696845/df4b8411-1915-4d1b-81a2-381c2d8e5324)

English | [日本語](README.ja.md)

# discord-7dayspoll

## Overview

7DaysPoll is a Discord bot that helps your server pick a date.

<img width="464" height="704" alt="Example of a native Discord poll created by /poll, with a linked scheduled event" src="https://github.com/user-attachments/assets/c053cf6f-0879-42d2-81fe-e8a66b7191c5" />

## Features

- Create polls with 2-7 date options where voters can select multiple dates that work for them
- Create a server event, then move it to the most-voted day when the poll ends
- See how many people voted and who they are
- Post a reminder before a poll ends and announce the decided date
- End a poll early, and edit or cancel the event

## Adding the Bot to Your Server

Open the [invite link](https://discord.com/api/oauth2/authorize?client_id=1200049972129837107&permissions=580550729485376&scope=bot), select your server, and grant the [bot permissions](https://sut103.github.io/discord-7dayspoll/en/#bot-permissions).

## Creating Your First Poll

Create a poll in the channel where you want to post it. If you do not specify any options, it includes 7 days starting from today.

- **From the menu**: Long-press or right-click any message, choose `Apps` → `Create Poll`, and submit the form.
- **With a command**: Run `/poll`.

## Documentation

- [User Guide](https://sut103.github.io/discord-7dayspoll/en/): How to use the bot and frequently asked questions
- [Development & Operations Guide](DEVELOPMENT.md): Setting up the development environment, running tests, building with Docker, and self-hosting
