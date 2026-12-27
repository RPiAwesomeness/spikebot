# Spike Bot

See [current command behavior](docs/current-command-behavior.md) for the command inventory, known defects, and verification limits.

## Running Spike

From the repository root, create the following configuration files:

- `./.env/BotToken`: the bot token described below.
- `./.env/ServerIDs`: one server ID per line.
- `./.env/ChannelIDs`: one allowed channel ID per line.

Then start the bot with:

```sh
go run ./cmd
```

Run `go run ./cmd -h` to see options for alternative file paths and log levels. Default paths are relative to the working directory. Spike registers its commands on the configured servers at startup and removes them on normal shutdown.

## Discord bot setup

Follow Discord's [Getting Started guide](https://github.com/discord/discord-api-docs/blob/main/developers/quick-start/getting-started.mdx) for the full setup process:

1. In the [Discord Developer Portal](https://discord.com/developers/applications), create an application or select an existing one.
2. On its **Bot** page, under **Token**, select **Reset Token** and copy the bot token. You cannot view it again without regenerating it; resetting an existing token invalidates the old one.
3. On the same page, enable **Server Members Intent** under **Privileged Gateway Intents**. Discord may require approval for privileged intent access.
4. On the **Installation** page, configure **Guild Install** with the `bot` and `applications.commands` scopes and select the permissions the bot needs. Spike creates, edits, and deletes roles for guests, so include **Manage Roles** if you use guest commands. Select a Discord-provided install link and use it to install the app to your server.
5. Save the token in `./.env/BotToken`, with no `Bot ` prefix or trailing newline. Spike reads this file verbatim. Keep the token private and out of version control; if it is exposed, reset it and update the file.

