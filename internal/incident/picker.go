package incident

import (
	"context"
	"fmt"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/incident/v1/incidentv1connect"
	incidentv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/incident/v1"
	"github.com/charmbracelet/huh"
	"github.com/urfave/cli/v3"

	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/wizard"
)

func pickIncidentID(ctx context.Context, client incidentv1connect.IncidentServiceClient, includeClosed bool) (string, error) {
	s := output.StartSpinner("Fetching incidents...")
	req := &incidentv1.ListIncidentsRequest{}
	if includeClosed {
		req.SetLimit(100)
	} else {
		req.SetClosed(false)
		req.SetLimit(50)
	}
	resp, err := client.ListIncidents(ctx, req)
	if !includeClosed && err == nil && len(resp.GetIncidents()) == 0 {
		allReq := &incidentv1.ListIncidentsRequest{}
		allReq.SetLimit(25)
		resp, err = client.ListIncidents(ctx, allReq)
	}
	output.StopSpinner(s)
	if err != nil {
		return "", formatIncidentError(err, "", opGeneric)
	}

	incidents := resp.GetIncidents()
	if len(incidents) == 0 {
		return "", output.NewError(output.KindNotFound, "no incidents found")
	}

	options := make([]huh.Option[string], 0, len(incidents))
	for _, inc := range incidents {
		st := statusToString(inc.GetStatus())
		if inc.GetClosedAt() != "" {
			st += " (closed)"
		}
		label := fmt.Sprintf("#%s %s (%s · %s)", inc.GetId(), inc.GetTitle(), severityToString(inc.GetSeverity()), st)
		options = append(options, huh.NewOption(label, inc.GetId()))
	}
	return wizard.PickOne("Select an incident", options)
}

func requireOrPickID(ctx context.Context, cmd *cli.Command, client incidentv1connect.IncidentServiceClient, usage string, includeClosed bool) (string, error) {
	if id := cmd.Args().Get(0); id != "" {
		return id, nil
	}
	if wizard.CanPrompt() {
		return pickIncidentID(ctx, client, includeClosed)
	}
	return requireID(cmd, usage)
}
