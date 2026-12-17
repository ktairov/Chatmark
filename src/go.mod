module chatmark

go 1.27.3

require (
	github.com/coreos/go-oidc/v3 v3.21.0
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v0.7.4
	github.com/go-tex/math v0.68.0
	github.com/tetratelabs/wazero v1.12.0
	golang.org/x/crypto v0.58.0
	golang.org/x/image v0.46.0
	golang.org/x/net v0.60.0
	golang.org/x/sys v0.49.0
	golang.org/x/text v0.43.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/dsnet/compress v0.0.2-0.20230904184137-39efe44ab707 // indirect
	github.com/go-jose/go-jose/v4 v4.1.4 // indirect
	github.com/go-opentype/opentype v0.27.0 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/oauth2 v0.36.0 // indirect
)

replace github.com/go-tex/math => ./third_party/go-tex-math
