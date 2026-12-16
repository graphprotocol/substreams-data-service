package sidecar

import (
	"errors"
	"strings"
)

var networkAliases = map[string]string{
	"arb":              "arbitrum-one",
	"arb-one":          "arbitrum-one",
	"arbitrum":         "arbitrum-one",
	"arbitrum-mainnet": "arbitrum-one",
	"arbitrum-one":     "arbitrum-one",
	"base":             "base",
	"base-mainnet":     "base",
	"eth":              "mainnet",
	"eth-mainnet":      "mainnet",
	"ethereum":         "mainnet",
	"ethereum-mainnet": "mainnet",
	"mainnet":          "mainnet",
	"matic":            "polygon",
	"matic-mainnet":    "polygon",
	"polygon":          "polygon",
	"polygon-mainnet":  "polygon",
	"sepolia":          "sepolia",
}

func NormalizeNetwork(raw string) (string, error) {
	network := strings.TrimSpace(raw)
	if network == "" {
		return "", nil
	}

	network = strings.ToLower(network)
	network = strings.ReplaceAll(network, "_", "-")
	network = strings.Join(strings.Fields(network), "-")
	if network == "" {
		return "", errors.New("network is required")
	}

	if canonical, found := networkAliases[network]; found {
		return canonical, nil
	}

	return network, nil
}
