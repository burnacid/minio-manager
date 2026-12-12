# Changelog

All notable changes to MinIO Manager are documented here.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-12

### Added

- Footer with version, GitHub link and this changelog ("What's new").
- GitHub releases are created automatically with the notes from this changelog.
- Passkeys: passwordless sign-in (unlocks saved credentials through the WebAuthn PRF extension) or as a second factor.
- Two-factor authentication with an authenticator app (TOTP) and one-time recovery codes.
- Administrators can require two-factor authentication for all users and reset a user's 2FA.
- `PUBLIC_URL` setting for the public address (used for passkeys).
- Object browser: sort by name, size or last modified (click the column header); the choice is remembered.

## [0.1.0] - 2026-12-12

### Added

- App accounts: sign in with a username and password; the first account is created with a setup token.
- Multiple MinIO servers per account, each with its own credentials.
- Secret keys of saved servers are encrypted with a key derived from the account password.
- Overview of all servers: status, version, nodes, drives, users, buckets and usage.
- Server switcher in the header; all screens work on the active server.
- App user management for administrators: create, promote, reset password, delete.
- Users: create, enable/disable, change secret, attach policies and groups, delete.
- Groups: create, members, policies, enable/disable, delete.
- Policies: JSON editor, visual builder, and templates for per-user buckets (`username-*`).
- Access keys: create with name, description, expiry and restricting policy; secret shown once.
- Buckets: create with versioning, object locking and quota; delete with force; anonymous access presets.
- Creating a bucket is limited to the names the user's policy allows (e.g. the `username-` prefix is fixed).
- Object browser: folders, upload with progress, download, delete.
- Menu items the MinIO identity has no access to are hidden.
- Multi-platform Docker image (amd64, arm64) published to Docker Hub.
