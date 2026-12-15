#!/bin/bash

echo "Starting sevendayspoll initialization..."

# Keep combined worst-case time for both token fetches under 2 minutes (2 * (5*8s + 1+2+4+8s) = 110s)
FETCH_CONNECT_TIMEOUT=5
FETCH_MAX_TIME=8
FETCH_MAX_ATTEMPTS=5

fetch_http_200() {
  local url="$1"
  local header="$2"
  local attempt=1
  local delay=1
  local response
  local curl_exit
  local status

  FETCH_BODY=""
  FETCH_HTTP_STATUS=""
  FETCH_CURL_EXIT=0

  while [ "$attempt" -le "$FETCH_MAX_ATTEMPTS" ]; do
    response=$(curl -s --connect-timeout "$FETCH_CONNECT_TIMEOUT" --max-time "$FETCH_MAX_TIME" \
      -w '\n%%{http_code}' -H "$header" -- "$url" 2>/dev/null)
    curl_exit=$?

    if [ "$curl_exit" -eq 0 ]; then
      status=$(printf '%s\n' "$response" | tail -n 1)
      case "$status" in
        [0-9][0-9][0-9])
          ;;
        *)
          status="unknown"
          ;;
      esac

      if [ "$status" = "200" ]; then
        FETCH_BODY=$(printf '%s\n' "$response" | sed '$d')
        FETCH_HTTP_STATUS="$status"
        FETCH_CURL_EXIT=0
        return 0
      fi

      FETCH_HTTP_STATUS="$status"
      FETCH_CURL_EXIT=0

      case "$status" in
        408|429|5[0-9][0-9])
          ;;
        *)
          return 1
          ;;
      esac
    else
      FETCH_HTTP_STATUS=""
      FETCH_CURL_EXIT="$curl_exit"
    fi

    if [ "$attempt" -lt "$FETCH_MAX_ATTEMPTS" ]; then
      sleep "$delay"
      delay=$((delay * 2))
    fi
    attempt=$((attempt + 1))
  done

  return 1
}

log_fetch_failure() {
  local target="$1"
  if [ "$FETCH_CURL_EXIT" -ne 0 ]; then
    echo "Failed to retrieve $target (curl exit $FETCH_CURL_EXIT)"
  elif [ -n "$FETCH_HTTP_STATUS" ]; then
    echo "Failed to retrieve $target (HTTP $FETCH_HTTP_STATUS)"
  else
    echo "Failed to retrieve $target"
  fi
}

if ! fetch_http_200 \
  "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token" \
  "Metadata-Flavor: Google"; then
  log_fetch_failure "GCP access token"
  shutdown now
  exit 1
fi

if ! GCP_ACCESS_TOKEN=$(printf '%s\n' "$FETCH_BODY" | jq -er '.access_token | select(type == "string" and length > 0)' 2>/dev/null) || [ -z "$GCP_ACCESS_TOKEN" ]; then
  unset FETCH_BODY
  echo "Failed to retrieve GCP access token (missing or invalid token)"
  shutdown now
  exit 1
fi

if ! fetch_http_200 \
  "https://secretmanager.googleapis.com/v1/${SECRET_NAME_DISCORD}/versions/latest:access" \
  "Authorization: Bearer $GCP_ACCESS_TOKEN"; then
  unset FETCH_BODY GCP_ACCESS_TOKEN
  log_fetch_failure "Discord bot token"
  shutdown now
  exit 1
fi

if ! ENCODED_BOT_TOKEN=$(printf '%s\n' "$FETCH_BODY" | jq -er '.payload.data | select(type == "string" and length > 0)' 2>/dev/null) || [ -z "$ENCODED_BOT_TOKEN" ]; then
  unset FETCH_BODY GCP_ACCESS_TOKEN
  echo "Failed to retrieve Discord bot token (missing or invalid token)"
  shutdown now
  exit 1
fi

if ! DISCORD_BOT_TOKEN=$(printf '%s\n' "$ENCODED_BOT_TOKEN" | base64 -d 2>/dev/null) || [ -z "$DISCORD_BOT_TOKEN" ]; then
  unset FETCH_BODY GCP_ACCESS_TOKEN ENCODED_BOT_TOKEN
  echo "Failed to retrieve Discord bot token (invalid or empty decoded token)"
  shutdown now
  exit 1
fi

unset FETCH_BODY GCP_ACCESS_TOKEN ENCODED_BOT_TOKEN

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
