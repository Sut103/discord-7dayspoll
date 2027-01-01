English | [日本語](DEVELOPMENT.ja.md)

# Development & Operations Guide

For an overview of the bot, see [README.md](README.md). For how to use it, see the [user guide](https://sut103.github.io/discord-7dayspoll/en/).

## Development Environment

### Prerequisites

- [Visual Studio Code](https://code.visualstudio.com/)
- [Docker](https://www.docker.com/)
- [Dev Containers extension](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers)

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

3. Open the project in VS Code. Once opened, open the Command Palette and select "Dev Containers: Reopen in Container" to reopen the project inside the container.

4. Once inside the container, you can run the bot:
   ```
   cd app
   go run .
   ```

## Running Tests

Run the build, static analysis, and test suite locally. See [CONTRIBUTING.md](CONTRIBUTING.md) (in Japanese) for testing guidelines.

```bash
cd app
go build ./...
go vet ./...
go test -race ./...
```

CI runs the build and tests with `-race` automatically on every pull request and on every push to `main`. See [`.github/workflows/test.yml`](.github/workflows/test.yml) for details.

## Building with Docker

To build the Docker image:

```bash
docker build -t discord-7dayspoll .
```

The binary in the image is built for the amd64 architecture (`GOARCH=amd64` in [Dockerfile](Dockerfile)), so the image runs on amd64 hosts.

## Self-Hosting

### Using Docker

[Build the image](#building-with-docker) first.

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

## Infrastructure

For building and operating the GCP environment with Terraform, see [infra/README.md](infra/README.md) (in Japanese).
