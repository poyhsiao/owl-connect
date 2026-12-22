package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&Inspire{},
	&RotateKeys{},
	&MCPServe{},
	&CatalogImport{},
	&ProviderReadiness{},
	&ProviderBacklog{},
	&ProviderActions{},
	&CreateSuperAdmin{},
	&RunsPrune{},
}
