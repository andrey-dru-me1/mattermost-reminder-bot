package repositories

import (
	"database/sql"
	"fmt"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/dtos"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
)

const reminderCols = "id, owner, name, rule, channel, message, created_at, modified_at"

type multiScanner interface {
	Scan(dest ...any) error
}

func extractReminderFromRow(row multiScanner) (*models.Reminder, error) {
	var id int64
	var name, rule, channel string
	var owner, message sql.NullString
	var createdAtRaw, modifiedAtRaw any

	if err := row.Scan(
		&id,
		&owner,
		&name,
		&rule,
		&channel,
		&message,
		&createdAtRaw,
		&modifiedAtRaw,
	); err != nil {
		return nil, err
	}

	createdAt, err := normalizeTimestamp(createdAtRaw)
	if err != nil {
		return nil, err
	}
	modifiedAt, err := normalizeTimestamp(modifiedAtRaw)
	if err != nil {
		return nil, err
	}

	return &models.Reminder{
		ID:         id,
		Owner:      owner,
		Name:       name,
		Rule:       rule,
		Channel:    channel,
		Message:    message.String,
		CreatedAt:  createdAt,
		ModifiedAt: modifiedAt,
	}, nil
}

func GetReminder(db *sql.DB, dialect Dialect, reminderID int64) (*models.Reminder, error) {
	row := db.QueryRow(
		dialect.Rebind("SELECT "+reminderCols+" FROM reminders WHERE id = ?"),
		reminderID,
	)

	reminder, err := extractReminderFromRow(row)
	if err != nil {
		return nil, err
	}

	return reminder, nil
}

func GetReminders(db *sql.DB, dialect Dialect) ([]models.Reminder, error) {
	rows, err := db.Query(
		"SELECT " + reminderCols + " FROM reminders",
	)
	if err != nil {
		return nil, fmt.Errorf(
			"execute query to extract data from reminders table: %w",
			err,
		)
	}
	defer rows.Close()

	var reminders []models.Reminder

	for rows.Next() {
		reminder, err := extractReminderFromRow(rows)
		if err != nil {
			return nil, fmt.Errorf("extract reminder from row: %w", err)
		}

		reminders = append(reminders, *reminder)
	}

	return reminders, nil
}

func GetRemindersBy(
	db *sql.DB,
	dialect Dialect,
	column string,
	value string,
) ([]models.Reminder, error) {
	rows, err := db.Query(
		dialect.Rebind(fmt.Sprintf(
			"SELECT %s FROM reminders WHERE %s = ?",
			reminderCols,
			column,
		)),
		value,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"execute query to extract data from reminders table: %w",
			err,
		)
	}
	defer rows.Close()

	var reminders []models.Reminder

	for rows.Next() {
		reminder, err := extractReminderFromRow(rows)
		if err != nil {
			return nil, fmt.Errorf("extract reminder from row: %w", err)
		}

		reminders = append(reminders, *reminder)
	}

	return reminders, nil
}

func GetRemindersByChannel(
	db *sql.DB,
	dialect Dialect,
	channel string,
) ([]models.Reminder, error) {
	return GetRemindersBy(db, dialect, "channel", channel)
}

func GetRemindersByUser(
	db *sql.DB,
	dialect Dialect,
	user string,
) ([]models.Reminder, error) {
	return GetRemindersBy(db, dialect, "owner", user)
}

func UpdateReminderOwner(db *sql.DB, dialect Dialect, reminderID int64, userName string) error {
	res, err := db.Exec(
		dialect.Rebind(`UPDATE reminders SET owner = ? WHERE id = ?`),
		userName,
		reminderID,
	)
	if err != nil {
		return fmt.Errorf("update reminder owner: execute query: %w", err)
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update reminder owner: get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("update reminder owner: no rows was affected")
	}

	return nil
}

func CreateReminder(db *sql.DB, dialect Dialect, req dtos.ReminderDTO) (int64, error) {
	if dialect == DialectPostgres {
		var id int64
		err := db.QueryRow(
			dialect.Rebind(`INSERT INTO reminders (name, owner, rule, channel, message) VALUES (?, ?, ?, ?, ?) RETURNING id`),
			req.Name,
			req.Owner,
			req.Rule,
			req.Channel,
			req.Message,
		).Scan(&id)
		if err != nil {
			return 0, err
		}
		return id, nil
	}

	res, err := db.Exec(
		`INSERT INTO reminders (name, owner, rule, channel, message) VALUES (?, ?, ?, ?, ?)`,
		req.Name,
		req.Owner,
		req.Rule,
		req.Channel,
		req.Message,
	)
	if err != nil {
		return 0, err
	}

	lastInsertID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	return lastInsertID, nil
}

func DeleteReminder(db *sql.DB, dialect Dialect, reminderID int64) error {
	res, err := db.Exec(dialect.Rebind(`DELETE FROM reminders WHERE id = ?`), reminderID)
	if err != nil {
		return err
	}

	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return fmt.Errorf("reminder not found")
	}

	return nil
}
