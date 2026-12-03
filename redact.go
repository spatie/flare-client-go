package flare

import "strings"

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

// RedactURL returns url with the user name, the password, and the values of
// signed URL parameters, such as X-Amz-Signature, replaced by REDACTED. The
// integrations use it for every URL they send.
func RedactURL(url string) string {
	url, fragment, hasFragment := strings.Cut(url, "#")
	start, query, hasQuery := strings.Cut(url, "?")

	out := redactUserInfo(start)
	if hasQuery {
		out += "?" + redactQuery(query)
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

func redactQuery(query string) string {
	parameters := strings.Split(query, "&")
	for i, parameter := range parameters {
		key, _, hasValue := strings.Cut(parameter, "=")
		if hasValue && isRedactedKey(key) {
			parameters[i] = key + "=" + redacted
		}
	}

	return strings.Join(parameters, "&")
}

func isRedactedKey(key string) bool {
	for _, name := range redactedQueryKeys {
		if strings.EqualFold(key, name) {
			return true
		}
	}

	return false
}
