# Pair a Feishu test bot

English · [简体中文](feishu-pair.zh-CN.md)

Install Bash, Go (see `go.mod`), and `qrencode`. From the repository root:

```sh
bash scripts/feishu-pair.sh
```

Choose **Create** for a new test app or **Resume** for an unfinished session. The wizard prints the session directory and shows a QR code in compatible terminals. If the terminal cannot display it, open `feishu-pair.png` after `QR_READY`. Check `expires-at` and scan with your own Feishu account. Verify the app and authorization in Feishu before confirming. Do not share the code or QR image. The app secret stays in the local, owner-only `app-profile.json`.

After the app is available to your account and long-connection message events are enabled, continue in the same terminal. Send `/bind <code>` in a DM to the new bot using the account that scanned the QR code. The code is single-use and expires 10 minutes after issuance. Resume takes the previously printed absolute session path; it will not recreate an app if the code has expired. If it expires, the README's manual configuration path still works for the app you created.

**Pairing is not deployment.** The wizard does not publish the app, grant permissions on your behalf, join groups, or start the service. Configure a test project, start the service, and send `/help` in a DM to verify the deployment. For a project group, separately enable the group mention event, add the bot to the group, and bind the group to the project. Use a dedicated test app and fixture data, not a production group.

## Run the individual steps

```sh
go build -o ./feishu-pair ./cmd/feishu-pair
mkdir -p "$HOME/.local/share/hh-feishu-test"
session="$HOME/.local/share/hh-feishu-test/new-session"
./feishu-pair -terminal-qr -dir "$session"
./feishu-pair -bind -dir "$session"
```

The parent directory must already exist; the session directory must be new for registration. Omit `-terminal-qr` to generate only the PNG. Read the one-time `bind-code` locally. Only a DM from the original scanning account, received by the same app, can consume it. Successful binding writes `dm-binding.json` with the tenant, account, and DM identifiers. It does not create a ticket.
