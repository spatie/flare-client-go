package flare

import (
	"net/url"
	"slices"
	"strings"
)

const redacted = "REDACTED"

// redactedQueryKeys are the signatures and credentials of signed URLs.
// OpenTelemetry defines the names.
var redactedQueryKeys = []string{
	"X-Amz-Signature",
	"X-Amz-Credential",
	"X-Amz-Security-Token",
	"AWSAccessKeyId",
	"Signature",
	"sig",
	"X-Goog-Signature",
}

// defaultCensoredQueryKeys are the query parameters that are sensitive by
// default.
var defaultCensoredQueryKeys = []string{"token", "access_token", "password", "secret", "key", "api_key"}

// RedactURL returns url with the user name, the password, and the values of
// sensitive query parameters replaced by REDACTED. It uses the default list
// of sensitive names. See [WithCensoredQueryParameters].
func RedactURL(url string) string {
	return redactURL(url, defaultCensoredQueryKeys)
}

// RedactURL is like the function [RedactURL], with the names set by
// [WithCensoredQueryParameters]. The integrations use it for every URL they
// send.
func (c *Client) RedactURL(url string) string {
	return redactURL(url, c.cfg.censoredQuery)
}

func redactURL(url string, censored []string) string {
	url, fragment, hasFragment := strings.Cut(url, "#")
	start, query, hasQuery := strings.Cut(url, "?")

	out := redactUserInfo(start)
	if hasQuery {
		out += "?" + redactQuery(query, censored)
	}
	if hasFragment {
		out += "#" + fragment
	}

	return out
}

func redactUserInfo(start string) string {
	scheme, rest, found := strings.Cut(start, "://")
	if !found {
		return start
	}

	authority, path := rest, ""
	if slash := strings.Index(rest, "/"); slash >= 0 {
		authority, path = rest[:slash], rest[slash:]
	}
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return start
	}

	userInfo := redacted
	if strings.Contains(authority[:at], ":") {
		userInfo = redacted + ":" + redacted
	}

	return scheme + "://" + userInfo + authority[at:] + path
}

func redactQuery(query string, censored []string) string {
	parameters := strings.Split(query, "&")
	for i, parameter := range parameters {
		key, _, hasValue := strings.Cut(parameter, "=")
		if hasValue && isRedactedKey(key, censored) {
			parameters[i] = key + "=" + redacted
		}
	}

	return strings.Join(parameters, "&")
}

func isRedactedKey(key string, censored []string) bool {
	// A server reads "to%6Ben" as "token".
	if decoded, err := url.QueryUnescape(key); err == nil {
		key = decoded
	}
	isKey := func(name string) bool { return strings.EqualFold(key, name) }

	return slices.ContainsFunc(redactedQueryKeys, isKey) || slices.ContainsFunc(censored, isKey)
}
