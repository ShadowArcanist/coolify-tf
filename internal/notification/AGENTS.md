# Notification channels: facts for agents

`internal/notification` holds the notification channels of a team, settings resources on
`common.NewSettingsResource`.

Also for this package:
- "Settings (notifications, team, instance email)" in
  [`internal/common/AGENTS.md`](../common/AGENTS.md).

## Notification channels

- The API has no "send a test notification" route (v4.5.3 to v4.7.10), so no test proves a
  delivery. `TestAccNotification<Channel>_allEvents` sets every event toggle on and off (each must come back
  from GET), the Telegram topics and the Resend fields; v4.7 added `image_vulnerabilities_*` and
  `resend_from_*` (the case leaves them out before v4.7).
