---
id: PRD-YOOMI-001
title: Offline sync for the Yoomi mobile app
---

# Offline sync

## Problem

Field users lose work when the connection drops. Authentication tokens must be
refreshed without interrupting the user, and credentials are never stored in
this document.

## Requirements

- R1: Edits made offline are queued and replayed in order.
- R2: The API key is read from the environment at runtime (see `.env.example`).
- R3: A conflict shows both versions and lets the user choose.
