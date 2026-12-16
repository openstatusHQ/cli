package monitors

import (
	"context"
	"fmt"

	"buf.build/gen/go/openstatus/api/connectrpc/gosimple/openstatus/monitor/v1/monitorv1connect"
	"github.com/charmbracelet/huh"

	"github.com/openstatusHQ/cli/internal/api"
	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/wizard"
)

func pickMonitorID(ctx context.Context, client monitorv1connect.MonitorServiceClient, heartbeatOnly bool) (string, error) {
	s := output.StartSpinner("Fetching monitors...")
	resp, err := api.ListAllMonitors(ctx, client)
	output.StopSpinner(s)
	if err != nil {
		return "", output.FormatError(err, "monitors", "")
	}

	var options []huh.Option[string]
	if !heartbeatOnly {
		for _, m := range resp.GetHttpMonitors() {
			options = append(options, huh.NewOption(fmt.Sprintf("%s (%s) [http]", m.GetName(), m.GetId()), m.GetId()))
		}
		for _, m := range resp.GetTcpMonitors() {
			options = append(options, huh.NewOption(fmt.Sprintf("%s (%s) [tcp]", m.GetName(), m.GetId()), m.GetId()))
		}
		for _, m := range resp.GetDnsMonitors() {
			options = append(options, huh.NewOption(fmt.Sprintf("%s (%s) [dns]", m.GetName(), m.GetId()), m.GetId()))
		}
		for _, m := range resp.GetIcmpMonitors() {
			options = append(options, huh.NewOption(fmt.Sprintf("%s (%s) [icmp]", m.GetName(), m.GetId()), m.GetId()))
		}
		for _, m := range resp.GetGrpcMonitors() {
			options = append(options, huh.NewOption(fmt.Sprintf("%s (%s) [grpc]", m.GetName(), m.GetId()), m.GetId()))
		}
	}
	for _, m := range resp.GetHeartbeatMonitors() {
		options = append(options, huh.NewOption(fmt.Sprintf("%s (%s) [heartbeat]", m.GetName(), m.GetId()), m.GetId()))
	}

	if len(options) == 0 {
		if heartbeatOnly {
			return "", output.NewError(output.KindNotFound, "no heartbeat monitors found")
		}
		return "", output.NewError(output.KindNotFound, "no monitors found")
	}

	title := "Select a monitor"
	if heartbeatOnly {
		title = "Select a heartbeat monitor"
	}
	return wizard.PickOne(title, options)
}
