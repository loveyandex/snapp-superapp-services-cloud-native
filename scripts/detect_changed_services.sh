#!/bin/bash

# Detect changed services based on git diff
# Usage: ./detect_changed_services.sh [base_commit] [head_commit]

BASE_COMMIT=${1:-HEAD~1}
HEAD_COMMIT=${2:-HEAD}

CHANGED_SERVICES=""

# Check each service directory
if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/auth-service-java"; then
    CHANGED_SERVICES="$CHANGED_SERVICES auth-service"
fi

if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/payment-service-java"; then
    CHANGED_SERVICES="$CHANGED_SERVICES payment-service"
fi

if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/passenger-service-go"; then
    CHANGED_SERVICES="$CHANGED_SERVICES passenger-service"
fi

if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/driver-service-go"; then
    CHANGED_SERVICES="$CHANGED_SERVICES driver-service"
fi

if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/food-service-go"; then
    CHANGED_SERVICES="$CHANGED_SERVICES food-service"
fi

if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/market-service-go"; then
    CHANGED_SERVICES="$CHANGED_SERVICES market-service"
fi

if git diff --name-only $BASE_COMMIT $HEAD_COMMIT | grep -q "services/notification-service-go"; then
    CHANGED_SERVICES="$CHANGED_SERVICES notification-service"
fi

echo $CHANGED_SERVICES | xargs

