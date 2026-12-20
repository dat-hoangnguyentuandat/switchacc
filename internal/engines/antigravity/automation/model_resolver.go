package automation

import (
	"context"
	"strings"

	"switchacc/internal/engines/antigravity/connector"
)

type resolvedModelInfo struct {
	ModelID    string
	Alias      string
	Label      string
	LSDisabled bool
}

func (c *AutomationController) cacheResolvedModel(modelID, alias, label string) {
	if c == nil || strings.TrimSpace(modelID) == "" {
		return
	}
	c.mu.Lock()
	c.activeModelID = strings.TrimSpace(modelID)
	if strings.TrimSpace(alias) != "" {
		c.activeModelAlias = strings.TrimSpace(alias)
	}
	if strings.TrimSpace(label) != "" {
		c.activeModelLbl = strings.TrimSpace(label)
	}
	c.mu.Unlock()
}

func (c *AutomationController) lookupCatalogModel(modelID string) (connector.ClientModelConfig, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.modelCatalog) == 0 {
		return connector.ClientModelConfig{}, false
	}
	key := strings.ToLower(strings.TrimSpace(modelID))
	cfg, ok := c.modelCatalog[key]
	return cfg, ok
}

func (c *AutomationController) resolveModelByID(ctx context.Context, modelID string) resolvedModelInfo {
	id := strings.TrimSpace(modelID)
	if id == "" {
		return resolvedModelInfo{}
	}
	if cfg, ok := c.lookupCatalogModel(id); ok {
		return resolvedModelInfo{
			ModelID:    id,
			Alias:      cfg.EffectiveAlias(),
			Label:      cfg.Label,
			LSDisabled: cfg.Disabled,
		}
	}
	if client, err := c.findClient(ctx); err == nil && client != nil {
		if resID, alias, label, rerr := client.ResolveModelByIDWithAlias(ctx, id); rerr == nil && resID != "" {
			c.cacheResolvedModel(resID, alias, label)
			return resolvedModelInfo{ModelID: resID, Alias: alias, Label: label}
		}
	}
	return resolvedModelInfo{ModelID: id}
}

func (c *AutomationController) resolveOfflineCLIModel() resolvedModelInfo {
	if c.mgr != nil {
		if hint := strings.TrimSpace(c.mgr.ActiveCLIModelHint()); hint != "" {
			return resolvedModelInfo{ModelID: hint, Alias: hint}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return resolvedModelInfo{
		ModelID: c.activeModelID,
		Alias:   c.activeModelAlias,
		Label:   c.activeModelLbl,
	}
}

func (c *AutomationController) resolveModel(ctx context.Context) resolvedModelInfo {
	if client, err := c.findClient(ctx); err == nil && client != nil {
		if data, cerr := client.GetCascadeModelConfig(ctx); cerr == nil && data != nil {
			c.mu.Lock()
			if c.modelCatalog == nil {
				c.modelCatalog = make(map[string]connector.ClientModelConfig)
			}
			for _, item := range data.ClientModelConfigs {
				if k := strings.ToLower(strings.TrimSpace(item.ModelOrAlias.Model)); k != "" {
					c.modelCatalog[k] = item
				}
				if k := strings.ToLower(strings.TrimSpace(item.ModelID)); k != "" {
					c.modelCatalog[k] = item
				}
			}
			c.mu.Unlock()
			if sel := connector.SelectActiveCascadeModelConfig(data); sel != nil {
				id := strings.TrimSpace(sel.ModelOrAlias.Model)
				if id == "" {
					id = strings.TrimSpace(sel.ModelID)
				}
				alias := sel.EffectiveAlias()
				label := strings.TrimSpace(sel.Label)
				c.cacheResolvedModel(id, alias, label)
				return resolvedModelInfo{
					ModelID:    id,
					Alias:      alias,
					Label:      label,
					LSDisabled: sel.Disabled,
				}
			}
		}
	}
	return c.resolveOfflineCLIModel()
}

func (c *AutomationController) collectActiveModels(ctx context.Context) (primary resolvedModelInfo, coActive []string) {
	primary = c.resolveModel(ctx)
	threads, err := c.scanActiveThreads(ctx)
	if err != nil || len(threads) == 0 {
		return primary, nil
	}
	seen := make(map[string]struct{})
	if primary.ModelID != "" {
		seen[strings.ToLower(primary.ModelID)] = struct{}{}
	}
	for _, th := range threads {
		m := strings.TrimSpace(th.EffectiveModelID())
		if m == "" {
			continue
		}
		if primary.ModelID == "" {
			primary = resolvedModelInfo{ModelID: m, Alias: th.ModelSlug, Label: th.ModelLabel}
			seen[strings.ToLower(m)] = struct{}{}
			continue
		}
		k := strings.ToLower(m)
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			coActive = append(coActive, m)
		}
	}
	return primary, coActive
}
