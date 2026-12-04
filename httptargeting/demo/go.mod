module github.com/nikulex/gotunables/httptargeting/demo

go 1.24.0

require (
	github.com/nikulex/gotunables v0.6.0
	github.com/nikulex/gotunables/httptargeting v0.2.0
	github.com/nikulex/gotunables/httptargeting/geo/iso v0.1.0
	github.com/nikulex/gotunables/httptargeting/geo/mmdb v0.1.0
	github.com/nikulex/gotunables/webui v0.1.0
)

require (
	github.com/biter777/countries v1.7.5 // indirect
	github.com/emvi/iso-639-1 v1.1.1 // indirect
	github.com/mileusna/useragent v1.3.5 // indirect
	github.com/oschwald/maxminddb-golang/v2 v2.1.1 // indirect
	golang.org/x/sys v0.38.0 // indirect
)

// the demo is of the code beside it
replace (
	github.com/nikulex/gotunables => ../../
	github.com/nikulex/gotunables/webui => ../../webui
)
