#!/usr/bin/env bash

# Bump Helm Chart version, appVersion, Dagger and sandbox kit versions to a given version number

set -e

die () {
    echo >&2 "$@"
    echo "usage: bump.sh [chartPath] [daggerPath] [version] [isCanary]"
    exit 1
}

## debug if desired
if [[ -n "${DEBUG}" ]]; then
    set -x
fi

[ "$#" -ge 3 ] || die "At least 3 arguments required, $# provided"

chart_yaml="${1}/Chart.yaml"
values_yaml="${1}/values.yaml"
dagger_main="${2}/main.go"
semVer="${3}"

## Changes in Chart.yaml
# If we are bumping to a canary version, we want to 
# - Replace the patch segment in the version (build or pre-release component are not valid)
# - Append `canary` to the chart Name
isCanary="${3:-false}"
if [[ "${isCanary}" == "true" ]]; then
    # i.e 1.0.2 => 1.0.2024122233
    chartVersion=$(cat ${chart_yaml} | awk -F'[ .]' '/^version:/ {print $2"."$3}').${semVer}

    sed -i "s#^version:.*#version: ${chartVersion}#g" "${chart_yaml}"
    sed -i 's/^name: \(.*\)/name: \1-canary/' "${chart_yaml}"
else
    # We are not bumping to a canary version so we want to
    # Bump chart version MINOR and reset PATCH segment
    # A new release means a bump in the minor segment of the Chart and a reset of the patch one
    # i.e 1.0.2 => 1.1.0
    chartVersion=$(cat ${chart_yaml} | awk -F'[ .]' '/^version:/ {print $2"."$3+1"."0}')
    sed -i "s#^version:.*#version: ${chartVersion}#g" "${chart_yaml}"
fi

# AppVersion represents the container version
sed -i "s#^appVersion:.*#appVersion: ${semVer}#g" "${chart_yaml}"
# We want to also replace the images annotation tags
sed -i "s/:v.*/:${semVer}/g" "${chart_yaml}"

## Changes images in Values.yaml
sed -i "s/tag: .*/tag: \"${semVer}\"/g" "${values_yaml}"

## Update Dagger version
sed -i "s/chainloopVersion = \"v.*\"/chainloopVersion = \"${semVer}\"/" "${dagger_main}"

## Update platform (enterprise) CLI version from infoz endpoint
platform_version=$(curl -sf https://api.app.chainloop.dev/infoz | jq -r '.version')
if [[ -n "${platform_version}" && "${platform_version}" != "null" ]]; then
    sed -i "s/platformVersion  = \"v.*\"/platformVersion  = \"${platform_version}\"/" "${dagger_main}"
fi

## Update the Docker Sandboxes kit versions
# Each kit declares the Chainloop release it belongs to, tracking semVer like
# appVersion does, as plain semver: v3 kits reject a leading `v`.
# `schemaVersion:` is left alone by the ^version anchor.
# Matching nothing is an error, not a no-op: a silent skip here would leave the
# specs at the old version and the publish workflow would never fire.
shopt -s nullglob
kit_specs=(devel/sandbox-kit/*/spec.yaml)
[ "${#kit_specs[@]}" -gt 0 ] || die "no kit specs found under devel/sandbox-kit (run from the repo root)"
for kit_spec in "${kit_specs[@]}"; do
    sed -i "s#^version:.*#version: ${semVer#v}#" "${kit_spec}"
done

