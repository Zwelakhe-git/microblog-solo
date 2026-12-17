// models/enums.go
package models

type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

type ContentStatus string

const (
	StatusActive  ContentStatus = "active"
	StatusDeleted ContentStatus = "deleted"
	StatusBanned  ContentStatus = "banned"
	StatusHidden  ContentStatus = "hidden"
)