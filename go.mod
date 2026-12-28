module github.com/cplieger/animap

go 1.27.5

require (
	github.com/cplieger/animap/mapread v0.0.0-00010101000000-000000000000
	github.com/cplieger/go/slogx v1.1.1
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
)

require (
	github.com/cplieger/go/filesafe v1.3.0-dev.24 // indirect
	github.com/cplieger/go/httpclient/v2 v2.0.0-dev.38 // indirect
	github.com/cplieger/go/jsonx v1.1.1 // indirect
	github.com/cplieger/go/proxyrule v1.0.0-dev.2 // indirect
	github.com/cplieger/go/urlform v1.3.0-dev.5 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/cplieger/animap/mapread => ./mapread
