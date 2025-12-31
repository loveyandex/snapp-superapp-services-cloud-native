#!/bin/bash

# Update Helm values.yaml with new image tag
# Usage: ./update_helm_values.sh <service-name> <image-tag>

SERVICE=$1
IMAGE_TAG=$2

if [ -z "$SERVICE" ] || [ -z "$IMAGE_TAG" ]; then
    echo "Usage: $0 <service-name> <image-tag>"
    exit 1
fi

VALUES_FILE="deploy/helm/$SERVICE/values.yaml"

if [ ! -f "$VALUES_FILE" ]; then
    echo "Error: $VALUES_FILE not found"
    exit 1
fi

# Update image tag in values.yaml
if [[ "$OSTYPE" == "darwin"* ]]; then
    # macOS
    sed -i '' "s/tag:.*/tag: \"$IMAGE_TAG\"/" "$VALUES_FILE"
else
    # Linux
    sed -i "s/tag:.*/tag: \"$IMAGE_TAG\"/" "$VALUES_FILE"
fi

echo "Updated $VALUES_FILE with image tag: $IMAGE_TAG"

