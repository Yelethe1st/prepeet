package main

import (
	"context"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
)

// catalogAdapter presents the catalogue as the port the API declared:
// ADR-0005's translation, in the one place allowed to see catalog, content
// and api together.
type catalogAdapter struct {
	service *catalog.Service
}

func newCatalogAdapter(registry *content.Store) catalogAdapter {
	return catalogAdapter{service: catalog.NewService(wiring.NewRegistry(registry))}
}

func (a catalogAdapter) Catalogue(ctx context.Context, tenantID string) (api.CatalogueView, error) {
	parsed, err := a.service.Catalogue(ctx, tenantID)
	if err != nil {
		return api.CatalogueView{}, err
	}

	view := api.CatalogueView{}
	for _, discipline := range parsed.Disciplines {
		view.Disciplines = append(view.Disciplines, api.Discipline(discipline))
	}
	for _, role := range parsed.Roles {
		view.Roles = append(view.Roles, api.CatalogRole{
			ID: role.ID, Discipline: role.Discipline, Title: role.Title,
			Organisation: role.Organisation,
			Competencies: role.Competencies, Shapes: role.Shapes,
		})
	}
	for _, shape := range parsed.Shapes {
		view.Shapes = append(view.Shapes, api.InterviewShape{
			ID: shape.ID, Name: shape.Name, Description: shape.Description,
			Minutes: shape.Minutes,
		})
	}
	for _, persona := range parsed.Personas {
		view.Personas = append(view.Personas, api.CatalogPersona{
			ID: persona.ID, Name: persona.Name, Style: persona.Style,
			Voice: persona.Voice, Description: persona.Description,
			BestFor: persona.BestFor, Shapes: persona.Shapes,
		})
	}
	for _, drill := range parsed.Drills {
		view.Drills = append(view.Drills, api.CatalogDrill{
			ID: drill.ID, Title: drill.Title, Minutes: drill.Minutes,
			How: drill.How, Dimension: drill.Dimension,
		})
	}
	return view, nil
}
