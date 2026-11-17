fixtures.json is Node's own answers (domino's URL.js resolve, WHATWG
`new URL`, decodeURIComponent, base64url) for the cases jsurl models.
Regenerate with domino's `lib/URL.js` copied beside gen.cjs:

    cp node_modules/@mixmark-io/domino/lib/URL.js internal/jsurl/testdata/
    (cd internal/jsurl/testdata && node gen.cjs > fixtures.json && rm URL.js)
