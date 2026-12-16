package maintenance

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/huh"

	output "github.com/openstatusHQ/cli/internal/cli"
	"github.com/openstatusHQ/cli/internal/statuspage"
	"github.com/openstatusHQ/cli/internal/wizard"
)

type createInputs struct {
	PageID         string
	PageName       string
	Title          string
	Message        string
	From           string
	To             string
	ComponentIDs   []string
	componentNames map[string]string
	Notify         bool
	Confirmed      bool
}

func runCreateWizard(ctx context.Context, apiKey string, prefilled *createInputs, dur time.Duration) (*createInputs, error) {
	inputs := *prefilled

	s := output.StartSpinner("Fetching status pages...")
	pages, err := wizard.FetchStatusPages(ctx, apiKey)
	output.StopSpinner(s)
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no status pages found. Create one at https://www.openstatus.dev first, then run this command again")
	}

	if inputs.PageID == "" {
		if len(pages) == 1 {
			inputs.PageID = pages[0].GetId()
			output.PrintStderrHint("Using status page: %s (%s)", pages[0].GetTitle(), statuspage.StatusPageURL(pages[0]))
		} else {
			pageOptions := make([]huh.Option[string], 0, len(pages))
			for _, p := range pages {
				label := p.GetTitle() + " (" + statuspage.StatusPageURL(p) + ")"
				pageOptions = append(pageOptions, huh.NewOption(label, p.GetId()))
			}

			form1 := huh.NewForm(
				huh.NewGroup(
					huh.NewSelect[string]().
						Title("Status page").
						Options(pageOptions...).
						Filtering(true).
						Height(12).
						Value(&inputs.PageID),
				),
			).WithTheme(wizard.Theme())

			if err := form1.Run(); err != nil {
				return nil, wizard.HandleFormError(err)
			}
		}
	}

	for _, p := range pages {
		if p.GetId() == inputs.PageID {
			inputs.PageName = p.GetTitle()
			break
		}
	}

	s = output.StartSpinner("Fetching page components...")
	components, groups, err := wizard.FetchPageComponents(ctx, apiKey, inputs.PageID)
	output.StopSpinner(s)
	if err != nil {
		return nil, err
	}

	var fields []huh.Field

	if len(components) > 0 {
		groupMap := make(map[string]string, len(groups))
		for _, g := range groups {
			groupMap[g.GetId()] = g.GetName()
		}

		inputs.componentNames = make(map[string]string, len(components))
		compOptions := make([]huh.Option[string], 0, len(components))
		for _, c := range components {
			label := c.GetName()
			if gid := c.GetGroupId(); gid != "" {
				if gname, ok := groupMap[gid]; ok {
					label += " (" + gname + ")"
				}
			}
			inputs.componentNames[c.GetId()] = label
			compOptions = append(compOptions, huh.NewOption(label, c.GetId()))
		}

		if len(prefilled.ComponentIDs) == 0 {
			fields = append(fields, huh.NewMultiSelect[string]().
				Title("Components").
				Options(compOptions...).
				Filterable(true).
				Height(10).
				Value(&inputs.ComponentIDs))
		}
	}

	if inputs.Title == "" {
		fields = append(fields, huh.NewInput().
			Title("Title").
			Validate(wizard.NotEmpty("title")).
			Value(&inputs.Title))
	}

	if inputs.Message == "" {
		fields = append(fields, huh.NewText().
			Title("Message").
			Validate(wizard.NotEmpty("message")).
			Value(&inputs.Message))
	}

	if inputs.From == "" {
		fields = append(fields, huh.NewInput().
			Title("From (RFC 3339 or relative)").
			Placeholder("now, +1h, or 2026-12-16T15:00:00Z").
			Validate(wizard.ValidTimeInput("from")).
			Value(&inputs.From))
	}

	if dur == 0 && inputs.To == "" {
		fields = append(fields, huh.NewInput().
			Title("To (RFC 3339 or duration from start)").
			Placeholder("+2h, 2h, or 2026-12-16T17:00:00Z").
			Validate(wizard.ValidTimeInput("to")).
			Value(&inputs.To))
	}

	fields = append(fields, huh.NewConfirm().
		Title("Notify subscribers?").
		Value(&inputs.Notify))

	summaryNote := huh.NewNote().
		Title("Summary").
		DescriptionFunc(func() string {
			lines := [][2]string{
				{"Page", inputs.PageName},
			}
			if len(inputs.ComponentIDs) > 0 {
				names := make([]string, 0, len(inputs.ComponentIDs))
				for _, id := range inputs.ComponentIDs {
					if name, ok := inputs.componentNames[id]; ok {
						names = append(names, name)
					} else {
						names = append(names, id)
					}
				}
				lines = append(lines, [2]string{"Components", strings.Join(names, ", ")})
			}
			toSummary := inputs.To
			if toSummary == "" && dur > 0 {
				toSummary = fmt.Sprintf("start + %s", dur)
			}
			lines = append(lines,
				[2]string{"Title", inputs.Title},
				[2]string{"Message", inputs.Message},
				[2]string{"From", inputs.From},
				[2]string{"To", toSummary},
			)
			notifyStr := "no"
			if inputs.Notify {
				notifyStr = "yes"
			}
			lines = append(lines, [2]string{"Notify", notifyStr})
			return wizard.BuildSummary(lines)
		}, &inputs)

	form2 := huh.NewForm(
		huh.NewGroup(fields...),
		huh.NewGroup(
			summaryNote,
			huh.NewConfirm().
				Title("Create this maintenance?").
				Value(&inputs.Confirmed),
		),
	).WithTheme(wizard.Theme())

	if err := form2.Run(); err != nil {
		return nil, wizard.HandleFormError(err)
	}

	if !inputs.Confirmed {
		return nil, output.NewError(output.KindCancelled, "Aborted.")
	}

	return &inputs, nil
}
