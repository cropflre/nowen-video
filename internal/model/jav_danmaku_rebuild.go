package model

import "time"

// JavDanmakuRebuild stores the last restorable snapshot per media item.
type JavDanmakuRebuild struct {
	MediaID    string `gorm:"primaryKey;type:text"`
	UndoID     string `gorm:"type:text;not null"`
	BeforeJSON string `gorm:"type:text;not null"`
	AfterHash  string `gorm:"type:text;not null"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
