// Package lkrequest is the Go binding for lkrequest, an HTTP client written in
// Rust that controls the TLS, HTTP/2 and HTTP/3 (QUIC) fingerprints of its
// requests byte for byte, so that they match a chosen browser's.
//
// The package wraps lkrequest-ffi, the library's C ABI. With the default
// engine the library is embedded for linux/amd64, windows/amd64 and
// darwin/arm64, so programs need nothing else installed.
//
// # Quick start
//
// [Get] and [PostJSON] send a request through a client and session that the
// whole process shares:
//
//	resp, err := lkrequest.Get("https://example.com")
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer resp.Close()
//	fmt.Println(resp.StatusCode(), resp.String())
//
// # Clients, sessions and requests
//
// A [Client] holds what stays the same between requests: the fingerprint,
// TLS settings, timeouts and limits. Create one with [NewClient],
// [NewDefaultClient] or [NewClientBuilder], and share it.
//
// A [Session] is created from a client and keeps the state requests build up:
// the connection pool and the cookies, along with the proxy, redirect and
// retry settings. Create one with [NewSession] or [NewSessionBuilder]. Client
// and Session are safe for concurrent use.
//
// A [Request] is created from a session, by [Session.Get] and the other verb
// methods or by [NewRequest], and is sent once: [Request.Send] and the other
// send methods consume it, and sending it again returns [ErrRequestConsumed].
// [Request.Clone] makes a copy to send again. A Request is not safe for
// concurrent use.
//
// [Request.Send] returns a [Response] whose body has been read in full;
// [Request.SendStreaming] returns a [StreamingResponse], an [io.ReadCloser]
// over the body as it arrives.
//
// # Fingerprints
//
// A preset names a browser fingerprint, such as "chrome_158", and
// [ListPresetsJSON] lists the presets the loaded library knows. A client
// built without one uses the library's default preset, header order included.
// [ClientBuilder.SetRandomize] varies the fingerprint per session or per
// connection, and [ClientBuilder.SetPresetJSON] loads a custom one.
// [ExtractTLSProfileJSON] turns a captured ClientHello into a TLS profile for
// [ClientBuilder.SetTLSProfileJSON].
//
// # Errors
//
// A failure the library reports is returned as an [*LkError], which carries
// an [ErrorCode], the [Phase] of the request that failed and whether trying
// again may succeed:
//
//	var lkErr *lkrequest.LkError
//	if errors.As(err, &lkErr) {
//		fmt.Println(lkErr.Code(), lkErr.Phase(), lkErr.IsRetryable())
//	}
//
// Builder and request setters return their receiver, so that calls can be
// chained. The first setter that fails records its error and later setters
// do nothing; Build, or the send method, then returns that error.
//
// # Releasing handles
//
// [Client], [Session], [Response], [StreamingResponse], [Multipart], the
// pools and their guards hold library resources and free them on Close. Close
// may be called more than once. A finalizer frees what is never closed, but
// closing promptly returns memory and connections sooner. A [Request] frees
// its handle when it is sent.
//
// # Binding engines
//
// By default the package loads the library with purego: it writes the
// embedded library to a directory under [os.TempDir] and opens it at run
// time, so no C compiler is needed. Building with the lkcgo tag links the
// library through cgo instead. A cgo binary loads the shared library when it
// starts: on darwin through an rpath to lib/darwin_arm64 of the module it was
// built from, on linux from LD_LIBRARY_PATH or the system library path, and
// on windows from the executable's directory or PATH.
//
// # Library versions
//
// [LibraryVersion] and [ABIVersion] identify the loaded library, and
// [FeatureSupported] reports whether it has an optional feature. A method
// that needs a feature the library lacks returns an error saying so, while
// the package itself still loads; builders and requests report that error
// from Build and the send method like any other setter error.
package lkrequest
