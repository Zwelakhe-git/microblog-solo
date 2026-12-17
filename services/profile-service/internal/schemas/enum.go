package schemas

type MediaType string

const (
	TypeImage MediaType = "image"
	TypeVideo MediaType = "video"
)

type PostStatus string

const (
	PostStatusHidden  PostStatus = "hidden"
	PostStatusActive  PostStatus = "active"
	PostStatusDeleted PostStatus = "deleted"
	PostStatusBanned  PostStatus = "banned"
)
