package v1

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"github.com/savorum/savorum/internal/configuration"
)

// InstanceConfiguration exposes settings and capabilities to clients.
type InstanceConfiguration struct {
	DisplayName        string                      `json:"display_name" maxLength:"100"`
	PublicURL          string                      `json:"public_url,omitempty" format:"uri"`
	DefaultLocale      string                      `json:"default_locale" maxLength:"100"`
	DefaultMeasurement string                      `json:"default_measurement" enum:"original,metric,us,au"`
	ImportPolicy       configuration.ImportPolicy  `json:"import_policy"`
	PrintDefaults      configuration.PrintDefaults `json:"print_defaults"`
	Capabilities       struct {
		MutableInstanceSettings bool `json:"mutable_instance_settings" doc:"Whether this build exposes a mutable instance-settings API"`
		Authentication          bool `json:"authentication" doc:"False until an authentication system is configured"`
	} `json:"capabilities"`
}

func registerConfiguration(api huma.API, service ConfigurationService, authEnabled bool) {
	huma.Register(api, huma.Operation{
		OperationID: "get-instance-configuration",
		Method:      "GET",
		Path:        "/api/v1/configuration",
		Summary:     "Get instance configuration",
		Tags:        []string{"Instance"},
	}, func(ctx context.Context, _ *struct{}) (*bodyEnvelope[InstanceConfiguration], error) {
		settings, err := service.Current(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("Could not resolve instance configuration", err)
		}

		body := fromConfiguration(settings)
		body.Capabilities.Authentication = authEnabled

		return &bodyEnvelope[InstanceConfiguration]{Body: body}, nil
	})
}

func fromConfiguration(settings configuration.InstanceSettings) InstanceConfiguration {
	return InstanceConfiguration{
		DisplayName:        settings.DisplayName,
		PublicURL:          settings.PublicURL,
		DefaultLocale:      settings.DefaultLocale,
		DefaultMeasurement: string(settings.DefaultMeasurement),
		ImportPolicy:       settings.ImportPolicy,
		PrintDefaults:      settings.PrintDefaults,
	}
}
