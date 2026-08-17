package domain

import "errors"

var (
	ErrTemperatureSensitiveRequiresFCL = errors.New("temperature-sensitive cargo requires full-container load (FCL)")
	ErrSlotNotAvailable                = errors.New("no slots available on voyage")
	ErrDGPreDeclarationRequired        = errors.New("dangerous goods pre-declaration required before loading")
	ErrBookingNotFound                 = errors.New("booking not found")
	ErrVoyageNotFound                  = errors.New("voyage not found")
	ErrInvalidPort                     = errors.New("invalid port code")
)
