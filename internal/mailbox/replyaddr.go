// Package mailbox receives customer emails into conversations, sends teammate
// replies back out by email, and records every ignored inbound message for
// administrators.
package mailbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"fmt"
	netmail "net/mail"
	"strconv"
	"strings"
)

const (
	// replyTagBytes is 16 bytes (128 bits) of HMAC-SHA256, encoded in unpadded
	// lowercase base32 (26 characters) so the local-part always fits well
	// within the 64-octet RFC 5321 limit.
	replyTagBytes = 16
	replyPrefix   = "reply+"
)

var replyBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// ReplyDomain returns the domain to use for signed Reply-To addresses:
// replyDomain if configured, otherwise the domain part of address.
func ReplyDomain(address, replyDomain string) string {
	if d := strings.ToLower(strings.TrimSpace(replyDomain)); d != "" {
		return d
	}
	if _, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(address)), "@"); ok {
		return domain
	}
	return ""
}

// FormatReplyAddress constructs a signed, case-insensitive Reply-To address for
// a conversation: reply+<base36(convID)>-<26-char base32 HMAC-SHA256[:16]>@<domain>.
func FormatReplyAddress(convID, mailboxID int64, secret []byte, domain string) string {
	convPart := strconv.FormatInt(convID, 36)
	tag := computeReplyTag(convID, mailboxID, secret)
	encoded := strings.ToLower(replyBase32.EncodeToString(tag))
	return replyPrefix + convPart + "-" + encoded + "@" + strings.ToLower(strings.TrimSpace(domain))
}

// ParseReplyAddress verifies a signed reply address for mailboxID using
// constant-time HMAC comparison and returns the conversation ID.
func ParseReplyAddress(raw string, mailboxID int64, secret []byte) (int64, bool) {
	if len(secret) == 0 || mailboxID <= 0 {
		return 0, false
	}
	addr := strings.TrimSpace(raw)
	if parsed, err := netmail.ParseAddress(addr); err == nil {
		addr = parsed.Address
	}
	local, domain, ok := strings.Cut(strings.ToLower(addr), "@")
	if !ok || domain == "" || len(local) > 64 {
		return 0, false
	}
	rest, ok := strings.CutPrefix(local, replyPrefix)
	if !ok {
		return 0, false
	}
	convPart, tagPart, ok := strings.Cut(rest, "-")
	if !ok || convPart == "" || tagPart == "" {
		return 0, false
	}
	convID, err := strconv.ParseInt(convPart, 36, 64)
	if err != nil || convID <= 0 || strconv.FormatInt(convID, 36) != convPart {
		return 0, false
	}
	gotTag, err := replyBase32.DecodeString(strings.ToUpper(tagPart))
	if err != nil || len(gotTag) != replyTagBytes {
		return 0, false
	}
	wantTag := computeReplyTag(convID, mailboxID, secret)
	if !hmac.Equal(gotTag, wantTag) {
		return 0, false
	}
	wantEncoded := strings.ToLower(replyBase32.EncodeToString(wantTag))
	if subtle.ConstantTimeCompare([]byte(tagPart), []byte(wantEncoded)) != 1 {
		return 0, false
	}
	return convID, true
}

func computeReplyTag(convID, mailboxID int64, secret []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = fmt.Fprintf(mac, "v1:%d:%d", mailboxID, convID)
	sum := mac.Sum(nil)
	return sum[:replyTagBytes]
}
