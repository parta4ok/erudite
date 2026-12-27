package postgres

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pkg/errors"

	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
)

var (
	_ common.Storage = (*Storage)(nil)
)

type Storage struct {
	db     *pgxpool.Pool
	once   sync.Once
	cancel context.CancelFunc
}

type StorageOption func(s *Storage)

func (s *Storage) setOptions(opts ...StorageOption) {
	for _, opt := range opts {
		opt(s)
	}
}

func NewStorage(connectionString string, opts ...StorageOption) (*Storage, error) {
	if strings.TrimSpace(connectionString) == "" {
		return nil, errors.Wrap(entities.ErrInvalidParam, "connection string is empty")
	}
	st := &Storage{}

	st.setOptions(opts...)

	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel

	db, err := pgxpool.New(ctx, connectionString)
	if err != nil {
		return nil, errors.Wrapf(entities.ErrInvalidParam, "connection creating error: %v", err.Error())
	}
	st.db = db

	return st, nil
}

func (s *Storage) Close() {
	s.once.Do(func() {
		s.cancel()
		s.db.Close()
	})
}

func (s *Storage) Ready(ctx context.Context) error {
	if err := s.db.Ping(ctx); err != nil {
		return errors.Wrapf(entities.ErrInternal, "postgres ping failure: %v", err)
	}
	return nil
}

func (s *Storage) GetUserByID(ctx context.Context, userID string) (*entities.User, error) {
	slog.Info("Get user by userID started")
	ctx, _, cancel := tracer.Start(ctx, "GetUserByIDPostgresSpan")
	defer cancel()

	params := []interface{}{userID}
	query := `SELECT uid, name, password_hash, rights, contacts, group_id, fullname FROM
	auth.users where uid = $1 LIMIT 1`

	return s.processRow(s.db.QueryRow(ctx, query, params...))

}

func (s *Storage) GetUserByUsername(ctx context.Context, userName string) (*entities.User, error) {
	slog.Info("Get user by name started")
	ctx, _, cancel := tracer.Start(ctx, "GetUserByUsernamePostgresSpan")
	defer cancel()

	params := []interface{}{userName}
	query := `SELECT uid, name, password_hash, rights, contacts, group_id, fullname FROM
	auth.users where name = $1 LIMIT 1`

	return s.processRow(s.db.QueryRow(ctx, query, params...))
}

func (s *Storage) processRow(row pgx.Row) (*entities.User, error) {
	slog.Info("processRow started")

	var (
		id           string
		username     string
		passwordHash string
		rights       []string
		contactsRaw  []byte
		groupIDRaw   interface{}
		fullname     string
	)

	if err := row.Scan(
		&id,
		&username,
		&passwordHash,
		&rights,
		&contactsRaw,
		&groupIDRaw,
		&fullname,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = errors.Wrap(entities.ErrNotFound, "user not found")
			slog.Error("user not found", "error", err.Error())
			return nil, err
		}
		err = errors.Wrapf(entities.ErrInternal, "get user failure: %v", err)
		slog.Error("get user failure", "error", err.Error())
		return nil, err
	}

	var contacts map[string]string
	if err := json.Unmarshal(contactsRaw, &contacts); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "unmarshal contacts failure: %v", err)
		slog.Error("unmarshal contacts failure", "error", err.Error())
		return nil, err
	}

	var groupID string
	if groupIDRaw != nil {
		groupID, _ = groupIDRaw.(string)
	}

	slog.Info("processRow completed")
	return &entities.User{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
		FullName:     fullname,
		Rights:       rights,
		Contacts:     contacts,
		GroupID:      groupID,
	}, nil
}

//nolint:funlen //ok
func (s *Storage) GetAllUsers(ctx context.Context) ([]*entities.User, error) {
	slog.Info("GetAllUsers started")
	ctx, span, cancel := tracer.Start(ctx, "GetAllUsersPostgresSpan")
	defer cancel()

	query := `SELECT uid, name, password_hash, rights, contacts, group_id, fullname FROM auth.users`

	rows, err := s.db.Query(ctx, query)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "query users failure: %v", err)
		slog.Error("query users failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}
	defer rows.Close()

	users := make([]*entities.User, 0)
	for rows.Next() {
		var (
			id           string
			username     string
			passwordHash string
			rights       []string
			contactsRaw  []byte
			groupIDRaw   interface{}
			fullname     string
		)

		if err := rows.Scan(
			&id,
			&username,
			&passwordHash,
			&rights,
			&contactsRaw,
			&groupIDRaw,
			&fullname,
		); err != nil {
			err = errors.Wrapf(entities.ErrInternal, "scan user failure: %v", err)
			slog.Error("scan user failure", "error", err.Error())
			span.SetError(err)
			return nil, err
		}

		var contacts map[string]string
		if err := json.Unmarshal(contactsRaw, &contacts); err != nil {
			err = errors.Wrapf(entities.ErrInternal, "unmarshal contacts failure: %v", err)
			slog.Error("unmarshal contacts failure", "error", err.Error())
			span.SetError(err)
			return nil, err
		}

		var groupID string
		if groupIDRaw != nil {
			groupID, _ = groupIDRaw.(string)
		}

		users = append(users, &entities.User{
			ID:           id,
			Username:     username,
			PasswordHash: passwordHash,
			FullName:     fullname,
			Rights:       rights,
			Contacts:     contacts,
			GroupID:      groupID,
		})
	}

	if err := rows.Err(); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "rows iteration failure: %v", err)
		slog.Error("rows iteration failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	slog.Info("GetAllUsers completed")
	return users, nil
}

func pgError(err error) error {
	var e *pgconn.PgError
	if errors.As(err, &e) {
		switch e.Code {
		case "23505":
			return errors.Wrap(entities.ErrAlreadyExists, e.Message)
		case "23503":
			return errors.Wrap(entities.ErrNotFound, e.Message)
		}
	}
	return errors.Wrapf(entities.ErrInternal, "%v", err)
}

// guardLastRightHolder отказывает, когда пользователь — единственный носитель права.
func guardLastRightHolder(ctx context.Context, tx pgx.Tx, userID, right string) error {
	var (
		holder  bool
		holders int64
	)
	err := tx.QueryRow(ctx, `SELECT rights @> ARRAY[$2]::text[],
		(SELECT count(*) FROM auth.users WHERE rights @> ARRAY[$2]::text[])
		FROM auth.users WHERE uid = $1`, userID, right).Scan(&holder, &holders)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.Wrapf(entities.ErrNotFound, "user with id='%s' not found", userID)
	}
	if err != nil {
		return errors.Wrapf(entities.ErrInternal, "count right holders failure: %v", err)
	}

	if holder && holders == 1 {
		return errors.Wrap(entities.ErrInvalidState, "user is the last holder of the right")
	}

	return nil
}

//nolint:funlen //use spaces for visual division of block code
func (s *Storage) StoreUser(ctx context.Context, user *entities.User) error {
	slog.Info("StoreUser started")
	ctx, span, cancel := tracer.Start(ctx, "StoreUserPostgresSpan")
	defer cancel()

	contactsRaw, err := json.Marshal(user.Contacts)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "marshal failure: %v", err)
		slog.Error("marshal failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	var gid interface{}
	if user.GroupID != "" {
		gid = user.GroupID
	}

	var params = []interface{}{user.ID, user.Username, user.PasswordHash, user.Rights,
		contactsRaw, gid, user.FullName}
	query := `INSERT INTO auth.users (uid, name, password_hash, rights, contacts, group_id, fullname)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`

	if _, err = s.db.Exec(ctx, query, params...); err != nil {
		err = pgError(err)
		slog.Error("save user failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	slog.Info("StoreUser completed")
	return nil
}

func (s *Storage) RemoveUser(ctx context.Context, userID, protectedRight string) error {
	slog.Info("Removing user started")
	ctx, span, cancel := tracer.Start(ctx, "RemoveUserPostgresSpan")
	defer cancel()

	tx, err := s.db.Begin(ctx)
	if err != nil {
		err = pgError(err)
		slog.Error("begin transaction failure", "error", err.Error())
		span.SetError(err)
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := guardLastRightHolder(ctx, tx, userID, protectedRight); err != nil {
		slog.Error("remove user failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	query := `DELETE FROM auth.users WHERE uid = $1`
	args := []interface{}{userID}

	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		err = pgError(err)
		slog.Error("exec delete query failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	if tag.RowsAffected() == 0 {
		err = errors.Wrapf(entities.ErrNotFound, "not found user with id='%s'", userID)
		slog.Warn(err.Error())
		span.SetError(err)
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		err = pgError(err)
		slog.Error("commit transaction failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	slog.Info("Removing user finished")
	return nil
}

//nolint:funlen //ok
func (s *Storage) UpdateUser(ctx context.Context, user *entities.UserUpdate,
	protectedRight string) error {
	slog.Info("User update started")
	ctx, span, cancel := tracer.Start(ctx, "UpdateUserPostgresSpan")
	defer cancel()

	query := `
	UPDATE auth.users
	SET
		name = COALESCE($1, name),
		password_hash = COALESCE($2, password_hash),
		rights = COALESCE($3, rights),
		contacts = COALESCE($4, contacts),
		group_id = COALESCE($5, group_id),
		fullname = COALESCE($6, fullname)
	WHERE uid = $7;
	`
	args := make([]interface{}, 7)

	if val, ok := s.getUpdatedValue(user.Username); ok {
		args[0] = val
	}

	if val, ok := s.getUpdatedValue(user.PasswordHash); ok {
		args[1] = val
	}

	if val, ok := s.getUpdatedValue(user.Rights); ok {
		args[2] = val
	}

	if val, ok := s.getUpdatedValue(user.Contacts); ok {
		contactsRaw, err := json.Marshal(val)
		if err != nil {
			err = errors.Wrapf(entities.ErrInternal, "marshal contacts failure: %v", err)
			slog.Error("marshal contacts failure", "error", err.Error())
			span.SetError(err)
			return err
		}
		args[3] = contactsRaw
	}

	if val, ok := s.getUpdatedValue(user.GroupID); ok && val != "" {
		args[4] = val
	}

	if val, ok := s.getUpdatedValue(user.FullName); ok {
		args[5] = val
	}

	args[6] = user.ID

	removesRight := user.Rights != nil && !slices.Contains(*user.Rights, protectedRight)

	tx, err := s.db.Begin(ctx)
	if err != nil {
		err = pgError(err)
		slog.Error("begin transaction failure", "error", err.Error())
		span.SetError(err)
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if removesRight {
		if err := guardLastRightHolder(ctx, tx, user.ID, protectedRight); err != nil {
			slog.Error("update user failure with err", "error", err.Error())
			span.SetError(err)
			return err
		}
	}

	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		err = pgError(err)
		slog.Error("update user failure with err", "error", err.Error())
		span.SetError(err)
		return err
	}

	if tag.RowsAffected() == 0 {
		err = errors.Wrap(entities.ErrNotFound, "user with requested id not found")
		slog.Error("user with requested id not found", "error", err.Error())
		span.SetError(err)
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		err = pgError(err)
		slog.Error("commit transaction failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	return nil
}

func (s *Storage) getUpdatedValue[T any](arg *T) (T, bool) {
	if arg == nil {
		var defaultVal T
		return defaultVal, false
	}

	return *arg, true
}

//nolint:funlen //ok
func (s *Storage) GetLinkedUsers(ctx context.Context, userID string,
) (*entities.LinkedUsers, error) {
	slog.Info("GetLinkedUsers started")
	ctx, span, cancel := tracer.Start(ctx, "GetLinkedUsersPostgresSpan")
	defer cancel()

	args := []interface{}{userID}

	query := `
		SELECT
			student.uid,
			student.name,
			student.password_hash,
			student.rights,
			student.contacts,
			student.group_id,
			student.fullname,
			mentor.uid,
			mentor.name,
			mentor.password_hash,
			mentor.rights,
			mentor.contacts,
			mentor.group_id,
			mentor.fullname
		FROM auth.users student
		LEFT JOIN auth.groups g ON student.group_id = g.gid
		LEFT JOIN auth.users mentor ON g.linked_id = mentor.uid
		WHERE student.uid = $1`

	row := s.db.QueryRow(ctx, query, args...)

	// Mentor columns are nullable: LEFT JOIN yields NULL when the student has
	// no group or the linked mentor no longer exists.
	var (
		studentUID, studentName, studentPasswordHash, studentFullname string
		studentRights                                                 []string
		studentContactsRaw                                            []byte
		mentorUID, mentorName, mentorPasswordHash, mentorFullname     *string
		mentorRights                                                  []string
		mentorContactsRaw                                             []byte
		studentGroupIDRaw, mentorGroupIDRaw                           interface{}
	)

	if err := row.Scan(
		&studentUID,
		&studentName,
		&studentPasswordHash,
		&studentRights,
		&studentContactsRaw,
		&studentGroupIDRaw,
		&studentFullname,
		&mentorUID,
		&mentorName,
		&mentorPasswordHash,
		&mentorRights,
		&mentorContactsRaw,
		&mentorGroupIDRaw,
		&mentorFullname,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = errors.Wrapf(entities.ErrNotFound, "student with id '%s' not found", userID)
			slog.Error("student with id '%s' not found", "error", err.Error())
			span.SetError(err)
			return nil, err
		}
		err = errors.Wrapf(entities.ErrInternal, "get linked users failure: %v", err)
		slog.Error("get linked users failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	var studentContacts map[string]string
	if err := json.Unmarshal(studentContactsRaw, &studentContacts); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "unmarshal student contacts failure: %v", err)
		slog.Error("unmarshal student contacts failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	var studentGroupID string
	if studentGroupIDRaw != nil {
		studentGroupID, _ = studentGroupIDRaw.(string)
	}

	student := &entities.User{
		ID:           studentUID,
		Username:     studentName,
		PasswordHash: studentPasswordHash,
		FullName:     studentFullname,
		Rights:       studentRights,
		Contacts:     studentContacts,
		GroupID:      studentGroupID,
	}

	if mentorUID == nil {
		slog.Info("GetLinkedUsers completed without mentor")
		return &entities.LinkedUsers{
			Student:   student,
			Recipient: nil,
		}, nil
	}

	var mentorContacts map[string]string
	if err := json.Unmarshal(mentorContactsRaw, &mentorContacts); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "unmarshal mentor contacts failure: %v", err)
		slog.Error("unmarshal mentor contacts failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	var mentorGroupID string
	if mentorGroupIDRaw != nil {
		mentorGroupID, _ = mentorGroupIDRaw.(string)
	}

	mentor := &entities.User{
		ID:           *mentorUID,
		Username:     *mentorName,
		PasswordHash: *mentorPasswordHash,
		FullName:     *mentorFullname,
		Rights:       mentorRights,
		Contacts:     mentorContacts,
		GroupID:      mentorGroupID,
	}

	slog.Info("GetLinkedUsers completed")
	return &entities.LinkedUsers{
		Student:   student,
		Recipient: mentor,
	}, nil
}

func (s *Storage) AddGroup(ctx context.Context, gid, title, mentorID string) error {
	slog.Info("AddGroup started")
	ctx, span, cancel := tracer.Start(ctx, "AddGroupPostgresSpan")
	defer cancel()

	params := []interface{}{gid, title, mentorID}
	query := `INSERT INTO auth.groups (gid, title, linked_id) VALUES ($1, $2, $3)`

	_, err := s.db.Exec(ctx, query, params...)
	if err != nil {
		err = pgError(err)
		slog.Error("insert group failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	return nil
}

//nolint:funlen //ok
func (s *Storage) GetMentorGroups(ctx context.Context, mentorID string) (
	[]*entities.Group, error) {
	slog.Info("GetMentorsGroups started")
	ctx, span, cancel := tracer.Start(ctx, "GetMentorsGroupsPostgresSpan")
	defer cancel()

	params := []interface{}{mentorID}
	query := `SELECT gid, title FROM auth.groups WHERE linked_id = $1`

	rows, err := s.db.Query(ctx, query, params...)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "query groups failure: %v", err)
		slog.Error("query groups failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}
	defer rows.Close()

	groups := make([]*entities.Group, 0)
	gids := make([]string, 0)
	for rows.Next() {
		var (
			gid   string
			title string
		)
		if err := rows.Scan(&gid, &title); err != nil {
			err = errors.Wrapf(entities.ErrInternal, "scan group failure: %v", err)
			slog.Error("scan group failure", "error", err.Error())
			span.SetError(err)
			return nil, err
		}
		group := entities.NewGroup(gid, title)
		groups = append(groups, group)
		gids = append(gids, gid)
	}

	if err := rows.Err(); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "rows iteration failure: %v", err)
		slog.Error("rows iteration failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	if len(gids) == 0 {
		slog.Info("GetMentorsGroups completed with no groups")
		return groups, nil
	}

	queryStudents := `SELECT uid, name, fullname, group_id FROM auth.users WHERE group_id = ANY($1)`
	rowsStudents, err := s.db.Query(ctx, queryStudents, gids)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "query students failure: %v", err)
		slog.Error("query students failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}
	defer rowsStudents.Close()

	studentsMap := make(map[string][]*entities.Student)
	for rowsStudents.Next() {
		var (
			studentID   string
			studentName string
			studentFull string
			studentGID  string
		)
		if err := rowsStudents.Scan(&studentID, &studentName, &studentFull, &studentGID); err != nil {
			err = errors.Wrapf(entities.ErrInternal, "scan student failure: %v", err)
			slog.Error("scan student failure", "error", err.Error())
			span.SetError(err)
			return nil, err
		}
		student := entities.NewStudent(studentID, studentName, studentFull)
		studentsMap[studentGID] = append(studentsMap[studentGID], student)
	}

	if err := rowsStudents.Err(); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "rowsStudents iteration failure: %v", err)
		slog.Error("rowsStudents iteration failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	for _, group := range groups {
		if students, ok := studentsMap[group.GetID()]; ok {
			group.AddStudents(students)
		}
	}

	slog.Info("GetMentorsGroups completed")
	return groups, nil
}

//nolint:funlen,dupl //ok
func (s *Storage) GetAllGroups(ctx context.Context) ([]*entities.Group, error) {
	slog.Info("GetAllGroups started")
	ctx, span, cancel := tracer.Start(ctx, "GetAllGroupsPostgresSpan")
	defer cancel()

	query := `SELECT gid, title, linked_id FROM auth.groups`

	rows, err := s.db.Query(ctx, query)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "query groups failure: %v", err)
		slog.Error("query groups failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}
	defer rows.Close()

	groups := make([]*entities.Group, 0)
	gids := make([]string, 0)
	for rows.Next() {
		var (
			gid      string
			title    string
			linkedID string
		)
		if err := rows.Scan(&gid, &title, &linkedID); err != nil {
			err = errors.Wrapf(entities.ErrInternal, "scan group failure: %v", err)
			slog.Error("scan group failure", "error", err.Error())
			span.SetError(err)
			return nil, err
		}
		group := entities.NewGroup(gid, title)
		group.SetLinkedID(linkedID)
		groups = append(groups, group)
		gids = append(gids, gid)
	}

	if err := rows.Err(); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "rows iteration failure: %v", err)
		slog.Error("rows iteration failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	if len(gids) == 0 {
		slog.Info("GetAllGroups completed with no groups")
		return groups, nil
	}

	queryStudents := `SELECT uid, name, fullname, group_id FROM auth.users WHERE group_id = ANY($1)`
	rowsStudents, err := s.db.Query(ctx, queryStudents, gids)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "query students failure: %v", err)
		slog.Error("query students failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}
	defer rowsStudents.Close()

	studentsMap := make(map[string][]*entities.Student)
	for rowsStudents.Next() {
		var (
			studentID   string
			studentName string
			studentFull string
			studentGID  string
		)
		if err := rowsStudents.Scan(&studentID, &studentName, &studentFull, &studentGID); err != nil {
			err = errors.Wrapf(entities.ErrInternal, "scan student failure: %v", err)
			slog.Error("scan student failure", "error", err.Error())
			span.SetError(err)
			return nil, err
		}
		student := entities.NewStudent(studentID, studentName, studentFull)
		studentsMap[studentGID] = append(studentsMap[studentGID], student)
	}

	if err := rowsStudents.Err(); err != nil {
		err = errors.Wrapf(entities.ErrInternal, "rowsStudents iteration failure: %v", err)
		slog.Error("rowsStudents iteration failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	for _, group := range groups {
		if students, ok := studentsMap[group.GetID()]; ok {
			group.AddStudents(students)
		}
	}

	slog.Info("GetAllGroups completed")
	return groups, nil
}

func (s *Storage) GetGroupTitleByID(ctx context.Context, groupID string) (string, error) {
	slog.Info("GetGroupTitleByID started")
	ctx, span, cancel := tracer.Start(ctx, "GetGroupTitleByIDPostgresSpan")
	defer cancel()

	query := `SELECT title FROM auth.groups WHERE gid=$1`
	params := []interface{}{groupID}

	row := s.db.QueryRow(ctx, query, params...)

	var groupTitle string
	if err := row.Scan(&groupTitle); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = errors.Wrapf(entities.ErrNotFound,
				"group with id=%s not found, err:%v", groupID, err)
			span.SetError(err)
			slog.Error("group not found", "group_id", groupID, "error", err.Error())
			return "", err
		}
		err = errors.Wrapf(entities.ErrInternal, "get group title failed, id=%s, err:%v", groupID, err)
		span.SetError(err)
		slog.Error("get group title failed", "group_id", groupID, "error", err.Error())
		return "", err
	}

	return groupTitle, nil
}

func (s *Storage) StoreDynamicRegistrations(ctx context.Context,
	reg *entities.DynamicRegistrationParameters) error {
	slog.Info("StoreDynamicRegistrations started")
	ctx, span, cancel := tracer.Start(ctx, "StoreDynamicRegistrationsPostgresSpan")
	defer cancel()

	query := `
	INSERT INTO auth.dynamic_registrations
	(sid, code, provider, contact, created_at, approve_period)
	VALUES ($1, $2, $3, $4, $5, $6)
	`
	params := []any{reg.RegistrationID(), reg.Code(), reg.Provider(), reg.Contact(),
		reg.StartedAt(), reg.ApprovePeriod()}

	_, err := s.db.Exec(ctx, query, params...)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal,
			"insert dynamic registration parameters failure: %v", err)
		span.SetError(err)
		return err
	}

	return nil
}
