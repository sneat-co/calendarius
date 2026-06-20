module github.com/sneat-co/calendarius/backend

go 1.26

require (
	github.com/crediterra/money v0.3.1
	github.com/dal-go/dalgo v0.62.2
	github.com/sneat-co/contactus/backend v0.1.0
	github.com/sneat-co/sneat-core-modules v0.38.59
	github.com/sneat-co/sneat-go-core v0.55.4
	github.com/stretchr/testify v1.11.1
	github.com/strongo/delaying v0.2.1
	github.com/strongo/logus v0.4.1
	github.com/strongo/random v0.0.1
	github.com/strongo/slice v0.3.5
	github.com/strongo/strongoapp v0.31.36
	github.com/strongo/validation v0.0.8
	go.uber.org/mock v0.6.0
)

require (
	github.com/RoaringBitmap/roaring/v2 v2.18.2 // indirect
	github.com/alexsergivan/transliterator v1.0.1 // indirect
	github.com/bits-and-blooms/bitset v1.24.4 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/mschoch/smat v0.2.0 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/strongo/analytics v0.2.5 // indirect
	github.com/strongo/decimal v0.1.1 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/sneat-co/contactus/backend => ../../contactus/backend

replace github.com/sneat-co/sneat-core-modules => ../../sneat-core-modules
