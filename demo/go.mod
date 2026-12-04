module github.com/nikulex/gotunables/demo

go 1.25.0

require (
	github.com/jackc/pgx/v5 v5.13.0
	github.com/nikulex/gotunables v0.11.0
	github.com/nikulex/gotunables/store/consul v0.1.0
	github.com/nikulex/gotunables/store/pg v0.2.0
	github.com/nikulex/gotunables/webui v0.1.0
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

// the demos are of the code beside them
replace (
	github.com/nikulex/gotunables => ../
	github.com/nikulex/gotunables/store/consul => ../store/consul
	github.com/nikulex/gotunables/store/pg => ../store/pg
)
