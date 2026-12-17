package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"comment_service/internal/database"
	"comment_service/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrParentNotFound = errors.New("parent comment not found")
	ErrParentDeleted  = errors.New("parent comment is deleted")
	ErrParentMismatch = errors.New("parent comment belongs to another post")
	ErrBadReference   = errors.New("referenced entity does not exist")
)

type CommentRow struct {
	ID            uuid.UUID
	PostID        uuid.UUID
	AuthorID      uuid.UUID
	ParentID      *uuid.UUID
	ReplyToUserID *uuid.UUID
	Text          string
	Status        string
	CreatedAt     time.Time
	UpdatedAt     *time.Time
	AuthorName    string
	AuthorAvatar  *string
	LikesCount    int
	RepliesCount  int
}

type Owner struct {
	AuthorID uuid.UUID
	Status   string
}

const commentColumns = `c.id, c.post_id, c.author_id, c.parent_id, c.reply_to_user_id,
	c.text, c.status, c.created_at, c.updated_at, pr.username, pr.avatar_url,
	(SELECT count(*) FROM comment.comment_likes cl WHERE cl.comment_id = c.id)::int,
	(SELECT count(*) FROM comment.comments rc WHERE rc.parent_id = c.id)::int`

const commentFrom = ` FROM comment.comments c JOIN profile.profiles pr ON pr.id = c.author_id`

func scanComment(row interface{ Scan(dest ...any) error }) (CommentRow, error) {
	var c CommentRow
	err := row.Scan(&c.ID, &c.PostID, &c.AuthorID, &c.ParentID, &c.ReplyToUserID,
		&c.Text, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.AuthorName, &c.AuthorAvatar,
		&c.LikesCount, &c.RepliesCount)
	return c, err
}

// classify maps FK violations to a domain error so handlers can answer 400/404
// instead of 500.
func classify(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrBadReference
	}
	return err
}

func GetPostStatus(ctx context.Context, postID uuid.UUID) (string, error) {
	var status string
	err := database.Pool.QueryRow(ctx,
		`SELECT status FROM post.posts WHERE id = $1`, postID).Scan(&status)
	if errors.Is(err, errNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

func GetComment(ctx context.Context, id uuid.UUID) (CommentRow, error) {
	row := database.Pool.QueryRow(ctx,
		`SELECT `+commentColumns+commentFrom+` WHERE c.id = $1`, id)
	c, err := scanComment(row)
	if errors.Is(err, errNoRows) {
		return CommentRow{}, ErrNotFound
	}
	return c, err
}

func GetCommentOwner(ctx context.Context, id uuid.UUID) (Owner, error) {
	var o Owner
	err := database.Pool.QueryRow(ctx,
		`SELECT author_id, status FROM comment.comments WHERE id = $1`, id).
		Scan(&o.AuthorID, &o.Status)
	if errors.Is(err, errNoRows) {
		return Owner{}, ErrNotFound
	}
	return o, err
}

// CreateComment inserts a comment. A reply to a reply is attached to the root
// comment by the comments_normalize_parent trigger.
func CreateComment(ctx context.Context, postID, authorID uuid.UUID, text string,
	parentID, replyToUserID *uuid.UUID) (CommentRow, error) {
	if parentID != nil {
		var parentPost uuid.UUID
		var parentStatus string
		err := database.Pool.QueryRow(ctx,
			`SELECT post_id, status FROM comment.comments WHERE id = $1`, *parentID).Scan(&parentPost, &parentStatus)
		if errors.Is(err, errNoRows) {
			return CommentRow{}, ErrParentNotFound
		}
		if err != nil {
			return CommentRow{}, err
		}
		if parentPost != postID {
			return CommentRow{}, ErrParentMismatch
		}
		if parentStatus != string(models.StatusActive) {
			return CommentRow{}, ErrParentDeleted
		}
	}

	id := uuid.New()
	_, err := database.Pool.Exec(ctx,
		`INSERT INTO comment.comments (id, post_id, author_id, parent_id, reply_to_user_id, text)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		id, postID, authorID, parentID, replyToUserID, text)
	if err != nil {
		return CommentRow{}, classify(err)
	}
	return GetComment(ctx, id)
}

func UpdateComment(ctx context.Context, id uuid.UUID, text string) (CommentRow, error) {
	tag, err := database.Pool.Exec(ctx,
		`UPDATE comment.comments SET text = $2 WHERE id = $1 AND status = 'active'`, id, text)
	if err != nil {
		return CommentRow{}, err
	}
	if tag.RowsAffected() == 0 {
		return CommentRow{}, ErrNotFound
	}
	return GetComment(ctx, id)
}

// DeleteComment soft-deletes a comment: the row stays to keep the thread
// structure, the text is wiped and the client renders a placeholder.
func DeleteComment(ctx context.Context, id uuid.UUID) error {
	tag, err := database.Pool.Exec(ctx,
		`UPDATE comment.comments SET status = 'deleted', text = '' WHERE id = $1 AND status = 'active'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListComments returns a page of comments ordered by (created_at, id).
// parentID == nil selects root comments (newest first), otherwise the flat
// list of replies to that root (oldest first).
func ListComments(ctx context.Context, postID uuid.UUID, parentID *uuid.UUID,
	limit int, cur *Cursor) ([]CommentRow, error) {
	desc := parentID == nil

	sql := `SELECT ` + commentColumns + commentFrom + ` WHERE c.post_id = $1`
	args := []any{postID}
	if parentID == nil {
		sql += ` AND c.parent_id IS NULL`
	} else {
		sql += ` AND c.parent_id = $2`
		args = append(args, *parentID)
	}
	if cur != nil {
		op := ">"
		if desc {
			op = "<"
		}
		sql += ` AND (c.created_at, c.id) ` + op +
			` ($` + itoa(len(args)+1) + `, $` + itoa(len(args)+2) + `)`
		args = append(args, cur.CreatedAt, cur.ID)
	}
	order := "ASC"
	if desc {
		order = "DESC"
	}
	sql += ` ORDER BY c.created_at ` + order + `, c.id ` + order + ` LIMIT $` + itoa(len(args)+1)
	args = append(args, limit)

	rows, err := database.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var comments []CommentRow
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}
	return comments, rows.Err()
}

func LikeComment(ctx context.Context, userID, commentID uuid.UUID) error {
	_, err := database.Pool.Exec(ctx,
		`INSERT INTO comment.comment_likes (user_id, comment_id) VALUES ($1, $2)
		 ON CONFLICT DO NOTHING`, userID, commentID)
	return classify(err)
}

func UnlikeComment(ctx context.Context, userID, commentID uuid.UUID) error {
	_, err := database.Pool.Exec(ctx,
		`DELETE FROM comment.comment_likes WHERE user_id = $1 AND comment_id = $2`,
		userID, commentID)
	return err
}

// LikedBy returns which of the comment IDs are liked by the user.
func LikedBy(ctx context.Context, userID uuid.UUID, commentIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	liked := make(map[uuid.UUID]bool, len(commentIDs))
	if len(commentIDs) == 0 {
		return liked, nil
	}

	args := make([]any, 0, len(commentIDs)+1)
	args = append(args, userID)
	placeholders := make([]string, 0, len(commentIDs))
	for _, id := range commentIDs {
		args = append(args, id)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}

	query := `SELECT comment_id FROM comment.comment_likes
		WHERE user_id = $1 AND comment_id IN (` + strings.Join(placeholders, ",") + `)`
	rows, err := database.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		liked[id] = true
	}
	return liked, rows.Err()
}
