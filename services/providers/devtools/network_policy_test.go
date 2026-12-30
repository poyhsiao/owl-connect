package devtools

import (
	"context"

	"app/services/contract"
)

func devtoolsAllowPrivateContext() context.Context {
	return contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
}

func devtoolsBlockPrivateContext() context.Context {
	return contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false})
}
