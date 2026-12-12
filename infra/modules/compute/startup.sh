#!/bin/bash

echo "Starting sevendayspoll initialization..."

# Get secrets from Secret Manager
DISCORD_BOT_TOKEN=$(curl -s -H "Authorization: Bearer $(curl -s -H "Metadata-Flavor: Google" http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token | jq -r .access_token)" \
  "https://secretmanager.googleapis.com/v1/${SECRET_NAME_DISCORD}/versions/latest:access" | jq -r .payload.data | base64 -d)

if [ -z "$DISCORD_BOT_TOKEN" ]; then
  echo "Failed to retrieve Discord bot token"
  shutdown now
  exit 1
fi

# Use the image set by the deploy workflow, or fall back to the Terraform default
DEPLOY_IMAGE_RESPONSE=$(curl -s --connect-timeout 5 --max-time 10 --retry 5 --retry-connrefused -w '\n%%{http_code}' -H "Metadata-Flavor: Google" \
  http://metadata.google.internal/computeMetadata/v1/instance/attributes/deploy-image)
DEPLOY_IMAGE_STATUS=$(echo "$DEPLOY_IMAGE_RESPONSE" | tail -n 1)

case "$DEPLOY_IMAGE_STATUS" in
  200)
    IMAGE=$(echo "$DEPLOY_IMAGE_RESPONSE" | sed '$d')
    ;;
  404)
    IMAGE=""
    ;;
  *)
    echo "Failed to read deploy-image metadata (HTTP $DEPLOY_IMAGE_STATUS)"
    shutdown now
    exit 1
    ;;
esac

if [ -z "$IMAGE" ]; then
  IMAGE="${DEFAULT_DOCKER_IMAGE}"
fi

# Stop and remove existing container if it exists
docker stop sevendayspoll 2>/dev/null || true
docker rm sevendayspoll 2>/dev/null || true

# Pull Docker image
echo "Pulling Docker image $IMAGE..."
docker pull "$IMAGE" > /dev/null

if [ $? -ne 0 ]; then
  echo "Failed to pull Docker image"
  shutdown now
  exit 1
fi

# Run Docker container
echo "Starting Docker container..."
docker run -d \
  --name sevendayspoll \
  -e DISCORD_BOT_TOKEN="$DISCORD_BOT_TOKEN" \
  --log-driver=gcplogs \
  "$IMAGE" > /dev/null

if [ $? -ne 0 ]; then
  echo "Failed to start Docker container"
  shutdown now
  exit 1
fi

# Clean up unused Docker images (running container's image will be protected)
echo "Cleaning up unused Docker images..."
docker image prune -a -f > /dev/null 2>&1 || true

echo "sevendayspoll container started successfully"
