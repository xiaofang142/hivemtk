package model

import (
	"hivemtk-user/internal/pkg/sourcechannel"

	"gorm.io/gorm"
)

func (c *Customer) BeforeSave(*gorm.DB) error {
	if c != nil {
		c.SourceChannel = sourcechannel.Normalize(c.SourceChannel)
	}
	return nil
}

func (m *Clue) BeforeSave(*gorm.DB) error {
	if m != nil {
		m.SourceChannel = sourcechannel.Normalize(m.SourceChannel)
	}
	return nil
}
