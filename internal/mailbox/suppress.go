package mailbox

import (
	"slices"
	"strings"
)

// Ignored email reasons stored in ignored_emails.reason.
const (
	ReasonAutoSubmitted     = "auto_submitted"
	ReasonPrecedence        = "precedence"
	ReasonBounce            = "bounce"
	ReasonNotificationReply = "notification_reply"
	ReasonSelfSender        = "self_sender"
	ReasonBlockedContact    = "blocked_contact"
	ReasonEmptyBody         = "empty_body"
	ReasonParseError        = "parse_error"
)

// SuppressOptions supplies the mailbox and site addresses needed for loop and
// notification-reply suppression.
type SuppressOptions struct {
	MailboxAddress      string
	ReplyDomain         string
	NotificationFrom    string
	SiteHost            string
	AllMailboxAddresses []string
}

// ClassifyIgnored checks whether an inbound message must be suppressed rather
// than creating or replying to a conversation. Every suppressed message gets a
// structured reason and detail for the administrator audit list.
//
// X-Auto-Response-Suppress and Precedence: list alone are intentionally NOT
// suppressed: the former only requests not sending auto-replies, and group
// aliases (such as support@ distribution lists) commonly add Precedence: list.
func ClassifyIgnored(msg ParsedMessage, opts SuppressOptions) (reason, detail string, ignored bool) {
	if r, d, ok := checkNotificationReply(msg, opts); ok {
		return r, d, true
	}
	if r, d, ok := checkSelfSender(msg, opts); ok {
		return r, d, true
	}
	if r, d, ok := checkBounce(msg); ok {
		return r, d, true
	}
	if val := strings.TrimSpace(msg.Headers.Get("Auto-Submitted")); val != "" && !strings.EqualFold(val, "no") {
		return ReasonAutoSubmitted, "Auto-Submitted: " + cleanHeaderLine(val, 120), true
	}
	if val := strings.ToLower(strings.TrimSpace(msg.Headers.Get("Precedence"))); val != "" {
		switch val {
		case "bulk", "junk", "auto_reply", "auto-reply":
			return ReasonPrecedence, "Precedence: " + val, true
		}
	}
	return "", "", false
}

func checkNotificationReply(msg ParsedMessage, opts SuppressOptions) (string, string, bool) {
	siteHost := strings.ToLower(strings.TrimSpace(opts.SiteHost))
	isNotificationID := func(id string) bool {
		lower := strings.ToLower(strings.TrimSpace(id))
		if !strings.HasPrefix(lower, "notification-") {
			return false
		}
		if siteHost == "" {
			return true
		}
		_, host, ok := strings.Cut(lower, "@")
		return ok && host == siteHost
	}
	if msg.InReplyTo != "" && isNotificationID(msg.InReplyTo) {
		return ReasonNotificationReply, "reply to teammate notification " + msg.InReplyTo, true
	}
	for _, ref := range msg.References {
		if isNotificationID(ref) {
			return ReasonNotificationReply, "references teammate notification " + ref, true
		}
	}
	// If Greetwell sends N1 notifications from a dedicated no-reply address
	// distinct from the support mailbox, direct replies to it never become tickets.
	notifFrom := strings.ToLower(strings.TrimSpace(opts.NotificationFrom))
	mbAddr := strings.ToLower(strings.TrimSpace(opts.MailboxAddress))
	if notifFrom != "" && notifFrom != mbAddr {
		if slices.Contains(msg.EnvelopeTo, notifFrom) && !slices.Contains(msg.EnvelopeTo, mbAddr) {
			return ReasonNotificationReply, "addressed to notification sender " + notifFrom, true
		}
	}
	return "", "", false
}

func checkSelfSender(msg ParsedMessage, opts SuppressOptions) (string, string, bool) {
	from := strings.ToLower(strings.TrimSpace(msg.FromAddress))
	if from == "" {
		return "", "", false
	}
	if opts.MailboxAddress != "" && strings.EqualFold(from, opts.MailboxAddress) {
		return ReasonSelfSender, "sender matches mailbox address " + from, true
	}
	if opts.NotificationFrom != "" && strings.EqualFold(from, opts.NotificationFrom) {
		return ReasonSelfSender, "sender matches Greetwell notification address " + from, true
	}
	for _, addr := range opts.AllMailboxAddresses {
		if addr != "" && strings.EqualFold(from, addr) {
			return ReasonSelfSender, "sender matches configured mailbox " + from, true
		}
	}
	replyDomain := strings.ToLower(strings.TrimSpace(opts.ReplyDomain))
	if replyDomain != "" && strings.HasPrefix(from, replyPrefix) && strings.HasSuffix(from, "@"+replyDomain) {
		return ReasonSelfSender, "sender matches reply-to address " + from, true
	}
	return "", "", false
}

func checkBounce(msg ParsedMessage) (string, string, bool) {
	if msg.IsDSN {
		return ReasonBounce, "delivery status notification (multipart/report)", true
	}
	if rp := strings.TrimSpace(msg.Headers.Get("Return-Path")); rp == "<>" {
		return ReasonBounce, "empty Return-Path (<>)", true
	}
	from := strings.ToLower(strings.TrimSpace(msg.FromAddress))
	if from == "" {
		return ReasonBounce, "missing From address", true
	}
	local, _, _ := strings.Cut(from, "@")
	switch local {
	case "mailer-daemon", "mail-daemon":
		return ReasonBounce, "sender is " + from, true
	}
	return "", "", false
}
