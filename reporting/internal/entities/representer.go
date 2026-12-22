package entities

//go:generate mockgen -source=./representer.go -destination=./testdata/representer.go -package=testdata
type Representer interface {
	ConvertToFormat(format Format, report Report) ([]byte, error)
}
