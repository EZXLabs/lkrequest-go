package lkrequest

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
)

var (
	defaultOnce    sync.Once
	defaultClient  *Client
	defaultSession *Session
	defaultErr     error

	quicH3FeatureOnce      sync.Once
	quicH3FeatureSupported bool
)

// ABIVersion returns the version of the C ABI the loaded library implements.
func ABIVersion() uint32 {
	return ffi_lk_abi_version()
}

// LibraryVersion returns the version of the loaded library, such as
// "lkrequest-ffi/0.3.0".
func LibraryVersion() string {
	return goCString(ffi_lk_library_version())
}

// FeatureSupported reports whether the loaded library has the feature name,
// such as "quic-h3", "tls-session-cache" or "attempt-summary"; an unknown name
// reports false. For "quic-h3" it also checks a client's fingerprint, since
// older libraries do not report that feature.
func FeatureSupported(name string) bool {
	namePtr, nameBuf := stringToCString(name)
	supported := ffiBool(ffi_lk_feature_supported(namePtr))
	runtime.KeepAlive(nameBuf)
	if supported {
		return true
	}

	switch strings.ToLower(strings.TrimSpace(name)) {
	case "quic-h3":
		return detectQUICH3FeatureSupport()
	default:
		return false
	}
}

type fingerprintFeatureInfo struct {
	Quic json.RawMessage `json:"quic"`
}

// Older lkrequest-ffi builds expose QUIC/H3 APIs but may not advertise them
// through lk_feature_supported("quic-h3"). Fall back to the fingerprint JSON.
func detectQUICH3FeatureSupport() bool {
	quicH3FeatureOnce.Do(func() {
		client, err := NewClient("chrome_144")
		if err != nil {
			client, err = NewDefaultClient()
		}
		if err != nil || client == nil {
			return
		}
		defer client.Close()

		info, err := client.FingerprintInfoJSON()
		if err != nil {
			return
		}

		var payload fingerprintFeatureInfo
		if err := json.Unmarshal([]byte(info), &payload); err != nil {
			return
		}

		raw := strings.TrimSpace(string(payload.Quic))
		quicH3FeatureSupported = raw != "" && raw != "null"
	})

	return quicH3FeatureSupported
}

func getDefault() (*Session, error) {
	defaultOnce.Do(func() {
		var err error
		defaultClient, err = NewDefaultClient()
		if err != nil {
			defaultErr = err
			return
		}

		defaultSession, defaultErr = NewSession(defaultClient)
	})

	return defaultSession, defaultErr
}

// Get sends a GET request to url through a client and session that the whole
// process shares, created with the library's defaults on first use. Close the
// response when done.
func Get(url string) (*Response, error) {
	session, err := getDefault()
	if err != nil {
		return nil, fmt.Errorf("lk: default session init failed: %w", err)
	}

	req, err := NewRequest(session, "GET", url)
	if err != nil {
		return nil, err
	}

	return req.Send()
}

// PostJSON sends the JSON document jsonBody in a POST request to url, through
// the session Get uses. Close the response when done.
func PostJSON(url, jsonBody string) (*Response, error) {
	session, err := getDefault()
	if err != nil {
		return nil, fmt.Errorf("lk: default session init failed: %w", err)
	}

	req, err := NewRequest(session, "POST", url)
	if err != nil {
		return nil, err
	}

	return req.SetJSONBody(jsonBody).Send()
}
