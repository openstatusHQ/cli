package notification

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/notification/v1/notificationv1connect"
	notificationv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/notification/v1"
	"github.com/charmbracelet/huh"
	"github.com/urfave/cli/v3"

	"github.com/openstatusHQ/cli/internal/api"
	"github.com/openstatusHQ/cli/internal/auth"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type notificationDetail struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Provider   string         `json:"provider"`
	Data       map[string]any `json:"data"`
	MonitorIDs []string       `json:"monitor_ids"`
	CreatedAt  string         `json:"created_at"`
	UpdatedAt  string         `json:"updated_at"`
}

func extractNotificationData(data *notificationv1.NotificationData) (map[string]any, [][]string) {
	if data == nil {
		return map[string]any{}, [][]string{}
	}

	switch d := data.GetData().(type) {
	case *notificationv1.NotificationData_Discord:
		url := d.Discord.GetWebhookUrl()
		return map[string]any{"discord": map[string]any{"webhook_url": url}},
			[][]string{{"Webhook URL", url}}

	case *notificationv1.NotificationData_Email:
		email := d.Email.GetEmail()
		return map[string]any{"email": map[string]any{"email": email}},
			[][]string{{"Email", email}}

	case *notificationv1.NotificationData_Slack:
		url := d.Slack.GetWebhookUrl()
		return map[string]any{"slack": map[string]any{"webhook_url": url}},
			[][]string{{"Webhook URL", url}}

	case *notificationv1.NotificationData_GoogleChat:
		url := d.GoogleChat.GetWebhookUrl()
		return map[string]any{"google_chat": map[string]any{"webhook_url": url}},
			[][]string{{"Webhook URL", url}}

	case *notificationv1.NotificationData_GrafanaOncall:
		url := d.GrafanaOncall.GetWebhookUrl()
		return map[string]any{"grafana_oncall": map[string]any{"webhook_url": url}},
			[][]string{{"Webhook URL", url}}

	case *notificationv1.NotificationData_Pagerduty:
		key := d.Pagerduty.GetIntegrationKey()
		return map[string]any{"pagerduty": map[string]any{"integration_key": key}},
			[][]string{{"Integration Key", key}}

	case *notificationv1.NotificationData_Opsgenie:
		apiKey := d.Opsgenie.GetApiKey()
		region := opsgenieRegionToString(d.Opsgenie.GetRegion())
		return map[string]any{"opsgenie": map[string]any{"api_key": apiKey, "region": region}},
			[][]string{{"API Key", apiKey}, {"Region", region}}

	case *notificationv1.NotificationData_Ntfy:
		topic := d.Ntfy.GetTopic()
		serverUrl := d.Ntfy.GetServerUrl()
		hasToken := d.Ntfy.HasToken()

		jsonMap := map[string]any{"topic": topic, "has_token": hasToken}
		rows := [][]string{{"Topic", topic}}

		if serverUrl != "" {
			jsonMap["server_url"] = serverUrl
			rows = append(rows, []string{"Server URL", serverUrl})
		}

		tokenStatus := "not configured"
		if hasToken {
			tokenStatus = "configured"
		}
		rows = append(rows, []string{"Token", tokenStatus})

		return map[string]any{"ntfy": jsonMap}, rows

	case *notificationv1.NotificationData_Sms:
		phone := d.Sms.GetPhoneNumber() //nolint:staticcheck // deprecated values still exist on older resources
		return map[string]any{"sms": map[string]any{"phone_number": phone}},
			[][]string{{"Phone Number", phone}}

	case *notificationv1.NotificationData_Telegram:
		chatId := d.Telegram.GetChatId()
		return map[string]any{"telegram": map[string]any{"chat_id": chatId}},
			[][]string{{"Chat ID", chatId}}

	case *notificationv1.NotificationData_Webhook:
		endpoint := d.Webhook.GetEndpoint()
		jsonMap := map[string]any{"endpoint": endpoint}
		rows := [][]string{{"Endpoint", endpoint}}

		headers := d.Webhook.GetHeaders()
		if len(headers) > 0 {
			headerList := make([]map[string]any, 0, len(headers))
			for _, h := range headers {
				headerList = append(headerList, map[string]any{"key": h.GetKey(), "value": h.GetValue()})
				rows = append(rows, []string{"Header", h.GetKey() + ": " + h.GetValue()})
			}
			jsonMap["headers"] = headerList
		}

		return map[string]any{"webhook": jsonMap}, rows

	case *notificationv1.NotificationData_Whatsapp:
		phone := d.Whatsapp.GetPhoneNumber()
		return map[string]any{"whatsapp": map[string]any{"phone_number": phone}},
			[][]string{{"Phone Number", phone}}

	case *notificationv1.NotificationData_MsTeams:
		url := d.MsTeams.GetWebhookUrl()
		return map[string]any{"ms_teams": map[string]any{"webhook_url": url}},
			[][]string{{"Webhook URL", url}}

	default:
		return map[string]any{}, [][]string{}
	}
}

func GetNotificationInfo(ctx context.Context, client notificationv1connect.NotificationServiceClient, notificationId string, s *output.Spinner) error {
	if notificationId == "" {
		output.StopSpinner(s)
		fmt.Fprintln(os.Stderr, "Usage: openstatus notification info <notification-id>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Example: openstatus notification info 12345")
		return output.UsageErrorf("notification ID is required")
	}

	req := &notificationv1.GetNotificationRequest{}
	req.SetId(notificationId)
	resp, err := client.GetNotification(ctx, req)
	output.StopSpinner(s)
	if err != nil {
		return output.FormatError(err, "notification", notificationId)
	}

	n := resp.GetNotification()
	dataMap, dataRows := extractNotificationData(n.GetData())

	if output.IsJSONOutput() {
		monitorIDs := n.GetMonitorIds()
		if monitorIDs == nil {
			monitorIDs = []string{}
		}
		detail := notificationDetail{
			ID:         n.GetId(),
			Name:       n.GetName(),
			Provider:   providerToString(n.GetProvider()),
			Data:       dataMap,
			MonitorIDs: monitorIDs,
			CreatedAt:  n.GetCreatedAt(),
			UpdatedAt:  n.GetUpdatedAt(),
		}
		return output.PrintJSON(detail)
	}

	data := [][]string{
		{"ID", n.GetId()},
		{"Name", n.GetName()},
		{"Provider", providerToString(n.GetProvider())},
	}

	data = append(data, dataRows...)

	monitorIDs := n.GetMonitorIds()
	if len(monitorIDs) > 0 {
		data = append(data, []string{"Monitor IDs", strings.Join(monitorIDs, ", ")})
	} else {
		data = append(data, []string{"Monitor IDs", "none"})
	}

	data = append(data, []string{"Created At", output.FormatTimestamp(n.GetCreatedAt())})
	data = append(data, []string{"Updated At", output.FormatTimestamp(n.GetUpdatedAt())})

	output.RenderKeyValue("Notification:", data)

	return nil
}

func GetNotificationInfoWithHTTPClient(ctx context.Context, httpClient *http.Client, apiKey string, notificationId string) error {
	client := NewNotificationClientWithHTTPClient(httpClient, apiKey)
	return GetNotificationInfo(ctx, client, notificationId, nil)
}

func GetNotificationInfoCmd() *cli.Command {
	return &cli.Command{
		Name:  "info",
		Usage: "Get notification details",
		UsageText: `openstatus notification info <NotificationID>
  openstatus notification info 12345`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "access-token",
				Usage:   "OpenStatus API Access Token",
				Aliases: []string{"t"},
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			apiKey, err := auth.ResolveAccessToken(ctx, cmd)
			if err != nil {
				return err
			}
			notificationId := cmd.Args().Get(0)
			client := NewNotificationClient(apiKey)
			if notificationId == "" && wizard.CanPrompt() {
				ns := output.StartSpinner("Fetching notifications...")
				items, listErr := api.ListAllNotifications(ctx, client)
				output.StopSpinner(ns)
				if listErr != nil {
					return output.FormatError(listErr, "notification", "")
				}
				if len(items) == 0 {
					return output.NewError(output.KindNotFound, "no notifications found")
				}
				opts := make([]huh.Option[string], 0, len(items))
				for _, item := range items {
					opts = append(opts, huh.NewOption(fmt.Sprintf("%s (%s · %s)", item.GetName(), item.GetId(), providerToString(item.GetProvider())), item.GetId()))
				}
				notificationId, err = wizard.PickOne("Select a notification channel", opts)
				if err != nil {
					return err
				}
			}
			s := output.StartSpinner("Fetching notification...")
			err = GetNotificationInfo(ctx, client, notificationId, s)
			if err != nil {
				return err
			}
			return nil
		},
	}
}
