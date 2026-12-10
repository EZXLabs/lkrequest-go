package lkrequest

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// extExtractedMarker is a private-use extension type the tests add to an
// extracted profile, to find it again in the ClientHello the profile drives.
const extExtractedMarker = 0xfa12

// TestTLSProfileExtractionIsReported checks the feature names a library with
// TLS profile extraction reports.
func TestTLSProfileExtractionIsReported(t *testing.T) {
	requireTLSProfileExtraction(t)

	for _, name := range []string{"tls-profile-extraction", "tls-profile-json"} {
		if !FeatureSupported(name) {
			t.Errorf("FeatureSupported(%q) = false, want true", name)
		}
	}
}

// TestExtractTLSProfileReadsACapturedClientHello extracts the ClientHello a
// chrome_158 client sends: the profile takes the given name and keeps the
// trust anchor identifiers in the order sent, unshuffled, with a note to
// review that, and the handshake message alone or split across two records
// gives the same document as the record.
func TestExtractTLSProfileReadsACapturedClientHello(t *testing.T) {
	requireTLSProfileExtraction(t)
	record := captureClientHello(t, NewClientBuilder().SetPreset("chrome_158").SetVerify(false))
	doc, _ := decodeJSONValue(t, extractTLSProfile(t, "captured", record)).(map[string]any)

	profile, _ := doc["profile"].(map[string]any)
	if profile["name"] != "captured" {
		t.Errorf("profile name = %v, want %q", profile["name"], "captured")
	}

	sent, ok := clientHelloTrustAnchorIDs(t, record)
	if !ok {
		t.Fatal("the captured ClientHello carries no trust_anchors extension")
	}
	source := trustAnchorSource(t, "captured", map[string]any{"tls": profile}, "tls")
	if ids := jsonStrings(source["ids"]); !slices.Equal(ids, sent) || source["shuffle"] != false {
		t.Errorf("trust anchor source = %v, want the identifiers %v in the order sent, unshuffled", source, sent)
	}

	notes, _ := doc["requires_review"].([]any)
	reviewsShuffle := slices.ContainsFunc(notes, func(note any) bool {
		fields, _ := note.(map[string]any)
		return fields["field"] == "trust_anchor_ids.shuffle"
	})
	if !reviewsShuffle {
		t.Errorf("requires_review = %v, want a note on trust_anchor_ids.shuffle", notes)
	}

	// The same ClientHello, without its record header and split across two
	// records of the captured record's type and version.
	handshake := record[5:]
	var split []byte
	for _, fragment := range [][]byte{handshake[:40], handshake[40:]} {
		split = append(split, record[0], record[1], record[2], byte(len(fragment)>>8), byte(len(fragment)))
		split = append(split, fragment...)
	}
	for name, input := range map[string][]byte{"handshake message": handshake, "two records": split} {
		if got := decodeJSONValue(t, extractTLSProfile(t, "captured", input)); !reflect.DeepEqual(got, any(doc)) {
			t.Errorf("%s: the document differs from the one the record gives", name)
		}
	}
}

// TestExtractTLSProfileRejectsInvalidInput checks that input other than one
// complete ClientHello, and a name that is not UTF-8, return
// ErrInvalidArgument.
func TestExtractTLSProfileRejectsInvalidInput(t *testing.T) {
	requireTLSProfileExtraction(t)
	record := captureClientHello(t, NewClientBuilder().SetPreset("chrome_158").SetVerify(false))

	for _, tc := range []struct {
		name        string
		profileName string
		input       []byte
	}{
		{name: "no input", profileName: "captured", input: nil},
		{name: "truncated record", profileName: "captured", input: record[:len(record)-1]},
		{name: "byte after the handshake message", profileName: "captured", input: append(slices.Clone(record[5:]), 0)},
		{name: "name not UTF-8", profileName: "\xff", input: record},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document, err := ExtractTLSProfileJSON(tc.profileName, tc.input)
			var lkErr *LkError
			if !errors.As(err, &lkErr) || lkErr.Code() != ErrInvalidArgument {
				t.Errorf("ExtractTLSProfileJSON() = %.80q, %v; want an *LkError with ErrInvalidArgument", document, err)
			}
		})
	}
}

// TestExtractedTLSProfileDrivesTheClient edits an extracted profile to send
// one more extension and loads it with SetTLSProfileJSON beside a Firefox
// preset: FingerprintInfoJSON reports it as the TLS layer next to the
// preset's HTTP/2 one, and the client's next ClientHello carries the added
// extension.
func TestExtractedTLSProfileDrivesTheClient(t *testing.T) {
	requireTLSProfileExtraction(t)
	record := captureClientHello(t, NewClientBuilder().SetPreset("chrome_158").SetVerify(false))

	// Decode numbers as written, so the edited profile keeps them exactly.
	var doc struct {
		Profile map[string]any `json:"profile"`
	}
	decoder := json.NewDecoder(strings.NewReader(extractTLSProfile(t, "captured", record)))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatalf("decode the extracted document error = %v", err)
	}
	extensions, _ := doc.Profile["extensions"].([]any)
	doc.Profile["extensions"] = append(extensions, map[string]any{
		"extension_type": extExtractedMarker,
		"source":         map[string]any{"type": "raw_bytes", "data": "010203"},
	})
	edited, err := json.Marshal(doc.Profile)
	if err != nil {
		t.Fatalf("encode the edited profile error = %v", err)
	}

	build := func() *ClientBuilder {
		return NewClientBuilder().SetTLSProfileJSON(string(edited)).SetPreset("firefox_147")
	}
	got := builderFingerprint(t, build())
	if !reflect.DeepEqual(got["tls"], decodeJSONValue(t, string(edited))) {
		t.Errorf("tls = %v, want the edited profile", got["tls"])
	}
	if firefox := builderFingerprint(t, NewClientBuilder().SetPreset("firefox_147")); !reflect.DeepEqual(got["h2"], firefox["h2"]) {
		t.Errorf("h2 = %v, want firefox_147's", got["h2"])
	}

	sent, _ := decodeJSONValue(t, extractTLSProfile(t, "sent", captureClientHello(t, build().SetVerify(false)))).(map[string]any)
	observed, _ := sent["observed"].(map[string]any)
	sentExtensions, _ := observed["extensions"].([]any)
	carriesMarker := slices.ContainsFunc(sentExtensions, func(extension any) bool {
		fields, _ := extension.(map[string]any)
		return fields["extension_type"] == float64(extExtractedMarker) && reflect.DeepEqual(fields["data"], []any{1.0, 2.0, 3.0})
	})
	if !carriesMarker {
		t.Errorf("the ClientHello sent extensions %v, want one of type 0x%04x with payload 010203", sentExtensions, extExtractedMarker)
	}
}

// requireTLSProfileExtraction skips when the loaded library predates TLS
// profile extraction.
func requireTLSProfileExtraction(t *testing.T) {
	t.Helper()
	if ffi_lk_tls_profile_extract_json == nil {
		t.Skip("TLS profile extraction is not supported by the loaded lkrequest library")
	}
}

// extractTLSProfile returns ExtractTLSProfileJSON(name, hello), failing the
// test on an error.
func extractTLSProfile(t *testing.T, name string, hello []byte) string {
	t.Helper()
	document, err := ExtractTLSProfileJSON(name, hello)
	if err != nil {
		t.Fatalf("ExtractTLSProfileJSON(%q) error = %v", name, err)
	}
	return document
}

// captureClientHello builds builder into a client, sends one request to a
// server that keeps the ClientHello and hangs up, and returns the first TLS
// record the server received.
func captureClientHello(t *testing.T, builder *ClientBuilder) []byte {
	t.Helper()
	url, hellos := catchClientHellos(t)
	session := newTrustAnchorSession(t, buildTrustAnchorClient(t, builder))
	if resp, err := session.Get(url).SetTimeout(5000).Send(); err == nil {
		resp.Close()
		t.Fatal("a request succeeded against a server that hangs up after the ClientHello")
	}

	records := hellos()
	if len(records) == 0 {
		t.Fatal("the server received no ClientHello")
	}
	return records[0]
}
