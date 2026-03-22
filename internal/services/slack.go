package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"db-flow-backend/internal/models"
)

type SlackService struct {
	client      *http.Client
	frontendURL string
}

type SlackMessage struct {
	Text        string       `json:"text"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

type Attachment struct {
	Color     string  `json:"color"`
	Title     string  `json:"title"`
	TitleLink string  `json:"title_link,omitempty"`
	Text      string  `json:"text"`
	Fields    []Field `json:"fields,omitempty"`
}

type Field struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short,omitempty"`
}

type SlackNotificationType string

const (
	NotificationCreateMigration  SlackNotificationType = "create_migration"
	NotificationApproveMigration SlackNotificationType = "approve_migration"
	NotificationApplyMigration   SlackNotificationType = "apply_migration"
	NotificationFailMigration    SlackNotificationType = "fail_migration"
)

func NewSlackService(frontendURL string) *SlackService {
	return &SlackService{
		client:      &http.Client{},
		frontendURL: strings.TrimRight(frontendURL, "/"),
	}
}

type SlackSettingsDatabase interface {
	GetSlackSettings(ctx context.Context) (*models.SlackSettings, error)
}

func (s *SlackService) SendMigrationNotification(
	ctx context.Context,
	settings *models.SlackSettings,
	notificationType SlackNotificationType,
	migration *models.MigrationWithAuthor,
	userEmail string,
	environmentName string,
	databaseName string,
) error {
	if settings == nil || !settings.Enabled || settings.WebhookURL == nil || *settings.WebhookURL == "" {
		return nil // Notifications disabled or not configured
	}

	// Check if this notification type is enabled
	var enabledTypes []string
	if settings.NotificationTypes != nil {
		if err := json.Unmarshal([]byte(*settings.NotificationTypes), &enabledTypes); err != nil {
			log.Printf("Failed to parse slack notification types: %v", err)
			return nil
		}
	} else {
		// Default to all types if not specified
		enabledTypes = []string{
			string(NotificationCreateMigration),
			string(NotificationApproveMigration),
			string(NotificationApplyMigration),
			string(NotificationFailMigration),
		}
	}

	// Check if this notification type is in the enabled list
	typeEnabled := false
	for _, t := range enabledTypes {
		if t == string(notificationType) {
			typeEnabled = true
			break
		}
	}

	// Backward-compatibility: older Slack settings may have enabled apply notifications
	// but predate the fail_migration type. In that case, treat failures as enabled too.
	if !typeEnabled && notificationType == NotificationFailMigration {
		for _, t := range enabledTypes {
			if t == string(NotificationApplyMigration) {
				typeEnabled = true
				break
			}
		}
	}
	if !typeEnabled {
		log.Printf("Slack notification type disabled: %s", notificationType)
		return nil // This notification type is disabled
	}

	// Create Slack message
	message := s.buildMessage(notificationType, migration, userEmail, environmentName, databaseName)

	// Send to Slack
	jsonData, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("failed to marshal slack message: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", *settings.WebhookURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("failed to create slack request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send slack notification: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("slack notification failed with status: %d", resp.StatusCode)
	}

	log.Printf("Slack notification sent successfully for %s", notificationType)
	return nil
}

func (s *SlackService) buildMessage(
	notificationType SlackNotificationType,
	migration *models.MigrationWithAuthor,
	userEmail string,
	environmentName string,
	databaseName string,
) SlackMessage {
	var color, title, text string
	var fields []Field

	var titleLink string
	if migration != nil && migration.ID != [16]byte{} && s.frontendURL != "" {
		titleLink = fmt.Sprintf("%s/migrations/%s", s.frontendURL, migration.ID.String())
	}

	switch notificationType {
	case NotificationCreateMigration:
		color = "warning"
		title = "New Migration Created"
		text = fmt.Sprintf("Migration `%s` has been created", migration.Name)
		fields = []Field{
			{Title: "Version", Value: migration.Version, Short: true},
			{Title: "Author", Value: userEmail, Short: true},
		}
		if databaseName != "" {
			fields = append(fields, Field{Title: "Database", Value: databaseName, Short: true})
		}
		if migration.Description != nil && *migration.Description != "" {
			fields = append(fields, Field{Title: "Description", Value: *migration.Description, Short: false})
		}

		// Add SQL snippet
		sqlSnippet := migration.SQL
		if len(sqlSnippet) > 500 {
			sqlSnippet = sqlSnippet[:500] + "..."
		}
		fields = append(fields, Field{Title: "SQL Snippet", Value: fmt.Sprintf("```sql\n%s\n```", sqlSnippet), Short: false})

	case NotificationApproveMigration:
		color = "warning"
		title = "Migration Approved"
		text = fmt.Sprintf("Migration `%s` has been approved", migration.Name)
		fields = []Field{
			{Title: "Version", Value: migration.Version, Short: true},
			{Title: "Approved by", Value: userEmail, Short: true},
		}
		if environmentName != "" {
			fields = append(fields, Field{Title: "Environment", Value: environmentName, Short: true})
		}
		if databaseName != "" {
			fields = append(fields, Field{Title: "Database", Value: databaseName, Short: true})
		}

	case NotificationApplyMigration:
		color = "good"
		title = "Migration Applied"
		text = fmt.Sprintf("Migration `%s` has been applied to database", migration.Name)
		fields = []Field{
			{Title: "Version", Value: migration.Version, Short: true},
			{Title: "Applied by", Value: userEmail, Short: true},
		}
		if environmentName != "" {
			fields = append(fields, Field{Title: "Environment", Value: environmentName, Short: true})
		}
		if databaseName != "" {
			fields = append(fields, Field{Title: "Database", Value: databaseName, Short: true})
		}

	case NotificationFailMigration:
		color = "danger"
		title = "Migration Failed"
		text = fmt.Sprintf("Migration `%s` failed to apply", migration.Name)
		fields = []Field{
			{Title: "Version", Value: migration.Version, Short: true},
			{Title: "Applied by", Value: userEmail, Short: true},
		}
		if environmentName != "" {
			fields = append(fields, Field{Title: "Environment", Value: environmentName, Short: true})
		}
		if databaseName != "" {
			fields = append(fields, Field{Title: "Database", Value: databaseName, Short: true})
		}
	}

	return SlackMessage{
		Text: fmt.Sprintf("%s: %s", title, text),
		Attachments: []Attachment{
			{
				Color:     color,
				Title:     title,
				TitleLink: titleLink,
				Text:      text,
				Fields:    fields,
			},
		},
	}
}
