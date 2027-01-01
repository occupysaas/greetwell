# Tell the widget who signed in

Your server signs a short-lived token for the person signed in to your site. Greetwell checks it on each request.
That lets someone use the same contact on a phone and a computer. They can return to their chats on either device.

## Set it up

1. As an administrator, open **Team → Widget**. Turn on **Show widget on websites**, list your site's origins under
   **Allowed websites** and put the embed code before the closing body tag.
   An empty list lets any website use the widget. Only browsers enforce this list. A program
   can claim to come from any site.
2. Under **Signed-in users**, choose **Create secret**. Copy it before closing the dialog. You see it only once.
3. Save it on your server as `GREETWELL_WIDGET_SECRET`. **Use the text exactly as shown.** Don't decode it or add a newline.
   Anyone with the secret can sign in to the widget as any user. Keep it out of pages, source control and logs.
4. Add `/greetwell-token` to your site. Check the session on every request. Return 401 if nobody is signed in.
   Take the user ID from that session. Never let the browser choose whose token to issue.
   Return just the token as plain text over HTTPS with `Cache-Control: no-store`. Keep tokens out of logs too.

## Sign a token on the server

Use a JSON Web Token (JWT) signed with HS256. The whole token must fit in 8 KB. Claim names are case sensitive.

- `user_id` is required. Use a permanent ID you never reassign. Greetwell matches it exactly to the contact's
  `external_id`. Use 1 to 255 characters without a NUL. A whole number like `42` matches `"42"`.
  Fractions and exponents aren't accepted. Pass large IDs as text to avoid rounding.
- `exp` is required. Use Unix seconds, at most 24 hours ahead. The examples give each token one hour.
  Greetwell also checks `iat` and `nbf` if present. Clocks can differ by a minute.
- `email` and `name` can update the contact. Greetwell ignores an invalid email or name and accepts the rest of
  the token. Email never joins contacts. Other claims are ignored.

These functions use only the standard library. Call one with the signed-in user's ID as a string.

### Node.js

```js
const { createHmac } = require('node:crypto')

function widgetToken(userId) {
  const key = process.env.GREETWELL_WIDGET_SECRET
  if (!key) throw new Error('Missing widget secret')
  const encode = value => Buffer.from(JSON.stringify(value)).toString('base64url')
  const header = encode({ alg: 'HS256' })
  const body = encode({ user_id: userId, exp: Math.floor(Date.now() / 1000) + 3600 })
  const input = header + '.' + body
  return input + '.' + createHmac('sha256', key).update(input).digest('base64url')
}
```

### Go

```go
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"time"
)

func widgetToken(userID string) string {
	key := os.Getenv("GREETWELL_WIDGET_SECRET")
	if key == "" {
		panic("missing widget secret")
	}
	encode := base64.RawURLEncoding.EncodeToString
	header := encode([]byte(`{"alg":"HS256"}`))
	body, _ := json.Marshal(map[string]any{"user_id": userID, "exp": time.Now().Unix() + 3600})
	input := header + "." + encode(body)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(input))
	return input + "." + encode(mac.Sum(nil))
}
```

### Python

```python
import base64
import hmac
import json
import os
import time

def widget_token(user_id):
    key = os.environ["GREETWELL_WIDGET_SECRET"].encode()
    if not key:
        raise ValueError("Missing widget secret")

    def encode(data):
        return base64.urlsafe_b64encode(data).rstrip(b"=")

    header = encode(b'{"alg":"HS256"}')
    body = json.dumps({"user_id": user_id, "exp": int(time.time()) + 3600})
    data = header + b"." + encode(body.encode())
    signature = hmac.digest(key, data, "sha256")
    return (data + b"." + encode(signature)).decode("ascii")
```

### PHP 8

```php
<?php
function widgetToken(string $userId): string
{
    $key = getenv('GREETWELL_WIDGET_SECRET');
    if (!$key) {
        throw new RuntimeException('Missing widget secret');
    }
    $encode = fn(string $data) => rtrim(strtr(base64_encode($data), '+/', '-_'), '=');
    $header = $encode('{"alg":"HS256"}');
    $body = json_encode(['user_id' => $userId, 'exp' => time() + 3600], JSON_THROW_ON_ERROR);
    $input = $header . '.' . $encode($body);
    return $input . '.' . $encode(hash_hmac('sha256', $input, $key, true));
}
```

## Pass the token to the widget

On signed-in pages, add this before the embed code. Leave out `userJwt` for visitors.

```js
window.greetwellSettings = {
  ...window.greetwellSettings,
  userJwt: async () => {
    const response = await fetch('/greetwell-token', { cache: 'no-store' })
    if (!response.ok) throw new Error('Could not get a widget token')
    return response.text()
  }
}
```

You can pass a token string instead. With a function, the widget asks once for a fresh token when one expires.
On each page, the widget can ask for a token before anyone opens it. It checks for existing chats
once for a signed-in user and continues checking for unread answers if it finds one. Opening the widget
checks any stored visitor secret or user token and creates no contact. See [browser storage](privacy.md#the-website-widget).

When a signed-in user first sends a message, Greetwell finds or creates the user. A matching lead becomes a user.
If this browser has a valid visitor secret, the visitor's conversations, notes, tags and companies move to the user.
The user's details, subscription choice and last visit don't come from the visitor. A stale or blocked secret moves nothing
and doesn't prevent sign-in. The widget shows the contact's chats, including [Customer tickets](tickets.md)
the team started as chats for that contact. A signed token or the visitor secret for that contact opens them
even before the customer writes. A matching email address alone never does.

Customers see the type and state of their ticket and each change of state. Fields, private notes and
internal tickets stay hidden. Tickets started by email stay out of the widget. If someone replies to a
chat by email, [the email text and files stay out too](email.md#website-chats).

On a page that stays open, pass `userJwt` to `boot` or `update` when someone signs in.
An `update` without `userJwt` keeps the user. `Greetwell('update', { userJwt: null })` signs them out of the widget.
An explicit `undefined` does the same. A new `boot` reads settings afresh. Changing `window.greetwellSettings.userJwt`
also replaces an earlier override on the next update.

**When someone signs out of your site, call `Greetwell('shutdown')`.** Clear `window.greetwellSettings.userJwt`
and, if compatibility is on, `window.intercomSettings.intercom_user_jwt`. A later `boot` or `update` can read them again.
Shutdown forgets the visitor secret and asks the server to revoke it.
An issued token still works until it expires or you delete its signing secret.

## Live updates

Allow long-lived GET requests to `/widget/live` through your proxy. Forward the origin and authorization
headers and allow CORS preflights. Disable caching and response buffering for this route. Flush the
`text/event-stream` response as it arrives and set the idle timeout above the 25-second heartbeat.

The stream runs while the widget is open in a visible tab. It reports typing and public changes.
The widget fetches the messages again after reconnecting. If nothing arrives in the first 10 seconds,
it checks for changes every 15 seconds instead.

If your site requires Trusted Types and lists permitted policies, allow `greetwell` for the widget script.
If your image policy blocks blob URLs, visitors can download pictures by name.

## “We can’t tell who you are”

The widget couldn't confirm the user's identity. It won't start an anonymous visit instead. Open the browser's
developer console and look for a warning starting with `Greetwell:`. The warning leaves out the token.

- `userJwt failed` — the function threw an error. The example above does this for an HTTP error response.
- `userJwt timed out` — check that your endpoint answers within ten seconds.
- `token_invalid` — check for an HTML page returned with status 200, an empty body or a function that returns
  nothing. The widget ignores whitespace around the token. Check the secret, HS256, claim names and dates.
- `token_expired` — check both clocks and make sure the endpoint issues a fresh token each time.
- `Unauthorized` or `Unexpected visitor response` — check what your server or proxy returns for `/widget/visitor`.

Try again after fixing the cause. A network failure alone doesn't change who is signed in.

## Change a secret without a gap

You can have two secrets at once. Create the second and switch every server to it. Open the widget as a signed-in
user and check the new secret's last use in **Team → Widget**. Last use updates at most once an hour.
Give the last tokens signed with the old secret time to expire, including the minute of clock tolerance.
Then delete the old secret. Tokens signed with it stop working immediately.

**If a secret leaks, delete it immediately.** Don't wait for tokens to expire. Fix the leak, issue a new secret
and switch your servers to it. Check for misuse. People with old tokens will need fresh ones.

## Move from Intercom

Replace the old embed code with Greetwell's. To keep using `window.intercomSettings.intercom_user_jwt`, turn on
**Read window.intercomSettings** in **Team → Widget**. An explicit `userJwt` takes precedence.
Keep the same user IDs, sign with the new Greetwell secret and include `exp`. Replace any old `user_hash` with
a signed token. A hash or a plain `user_id` in page settings can't identify a user.

## Widget limits

A [network](privacy.md#networks-and-counts) is one IPv4 address or an IPv6 /64. The visitor
column applies to a contact or to the user ID in a signed token, even before a contact exists.
Signed-in users skip the network's 24-hour limits. The shorter network limits still apply.

| What counts | Window | Per visitor | Per network |
|---|---|---:|---:|
| New visitors | 15 minutes | — | 30 |
| New visitors | 24 hours | — | 200 |
| Messages | 15 minutes | 60 | 300 |
| Messages with files | 15 minutes | 5 | 20 |
| Messages | 24 hours | 300 | 2,000 |
| Files | 24 hours | 100 MB | 500 MB |
| Reading chats, messages and the unread dot together | 15 minutes | 600 | 6,000 |
| File downloads | 15 minutes | 200 | 2,000 |
| Settings, away status and help search, each separately | 15 minutes | — | 6,000 |

File sizes count after decoding, with 1 MB equal to 1,048,576 bytes. Servers share write counts.
Each server counts reads in memory and forgets them on restart. Failed visits and messages and
retries of the same message don't use the sending allowance. Wrong secrets and tokens still count.
At a limit the server returns 429 with `Retry-After`. The widget keeps the draft and files and
retries loading settings after the wait. For waits over an hour it suggests trying again tomorrow.

### Blocking a visitor

Open the contact and choose **More actions → Block**. The visitor sees “Chat is unavailable.”
Their messages are refused and never saved. To stop new visitors from the same network for
24 hours, tick the box before confirming. Other people in an office or on a mobile network may
share it. The box starts unchecked and appears only for a known, recent network. If it changes
while the dialog is open, check again. The compatible API blocks only the contact.

The network block applies to creating a visitor and to every message from that network, even
in a chat started elsewhere during the block. Both return 403 `blocked`. A visitor secret alone
doesn't exempt anyone. Signed-in users and people still in a widget chat that began before the
network was first blocked can keep writing. Everyone can still browse.

Unblocking the contact lifts only its own block. Repeating a block renews the 24 hours.
Overlapping blocks count from the first uninterrupted block and last until the last one ends.
Deleting a contact leaves the network blocked until expiry. Administrators can see who blocked
each network and when it expires under **Team → Widget**. Choose **Lift** to clear all blocks
on that network. The individual contacts stay blocked.

### Unusually many chats

If at least 50 chats start without sign-in in the last hour and that exceeds five times the
hourly average for the preceding seven days, Greetwell alerts administrators at most once in
24 hours. Chats from before this update count as visits without sign-in. Administrators can choose
notifications in the app and by email. Chat stays open.

### Programs in attachments

The widget refuses the whole message if a visitor attaches a program, identified by its file
extension or opening bytes. It names the file and removes it from the draft. Send again to
keep the text and other files. Use a ZIP file only if the team asked for one. Greetwell doesn't
inspect archives or scan for viruses. This check doesn't apply to email or teammates' files.
