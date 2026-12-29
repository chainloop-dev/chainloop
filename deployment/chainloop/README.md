# Chainloop Helm Chart

[Chainloop](https://github.com/chainloop-dev/chainloop) is an open-source software supply chain control plane, a single source of truth for artifacts plus a declarative attestation crafting process.

## Introduction

This chart bootstraps a [Chainloop](https://github.com/chainloop-dev/chainloop) deployment on a [Kubernetes](https://kubernetes.io) cluster using the [Helm](https://helm.sh) package manager.

## Prerequisites

- Kubernetes 1.19+
- Helm 3.2.0+
- PV provisioner support in the underlying infrastructure (If built-in PostgreSQL is enabled)

Compatibility with the following Ingress Controllers has been verified, other controllers might or might not work.

- [Nginx Ingress Controller](https://kubernetes.github.io/ingress-nginx/)
- [Traefik](https://doc.traefik.io/traefik/providers/kubernetes-ingress/)

The Ingress Controller, and every load balancer in front of it, must support HTTP/2 for the endpoints in [Exposed endpoints](#exposed-endpoints).

### Exposed endpoints

Chainloop needs two public endpoints. You set each hostname in the chart values. The examples use `chainloop.example`.

| Hostname | Service | Chart values | Requires HTTP/2 |
|---|---|---|---|
| `cp.chainloop.example` | Control plane | `controlplane.ingress`, `controlplane.service` | Yes |
| `cas.chainloop.example` | Artifact CAS | `cas.ingress`, `cas.service` | Yes |

Each endpoint serves HTTP and native gRPC. The control plane endpoint also serves gRPC-Web. The endpoints also accept HTTP/1.1 for browser and plain HTTP calls. Native gRPC calls on them need HTTP/2.

HTTP/2 must stay in place on the full path from a gRPC client to the pod. If a load balancer or proxy changes the connection to HTTP/1.1, native gRPC clients such as the `chainloop` CLI fail. The chart sets the HTTP/2 upstream annotations for the NGINX and Traefik controllers. For other controllers and for load balancers in front of the cluster, enable HTTP/2 yourself.

The chart also creates two deprecated gRPC-only endpoints. By default (`useLegacyGRPCEndpoints: true`), the clients still use them. These endpoints also need HTTP/2:

| Hostname | Service | Chart values | Status |
|---|---|---|---|
| `api.cp.chainloop.example` | Control plane, gRPC only | `controlplane.ingressAPI`, `controlplane.serviceAPI` | Deprecated |
| `api.cas.chainloop.example` | Artifact CAS, gRPC only | `cas.ingressAPI`, `cas.serviceAPI` | Deprecated |

The chart always creates the deprecated gRPC-only Services (`serviceAPI`), in both modes. It creates the deprecated Ingresses only when `controlplane.ingressAPI.enabled` and `cas.ingressAPI.enabled` are `true`, also in both modes. Existing CLI installations that use them continue to work. To move the clients to the shared endpoints, see [Migrate to the shared control plane and CAS endpoints](#migrate-to-the-shared-control-plane-and-cas-endpoints).

## TL;DR

Deploy Chainloop in [development mode](#development) by running

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop --set development=true
```

> **CAUTION**: Do not use this mode in production, for that, use the [standard mode](#standard-default) instead.

## Installing the Chart

This chart comes in **two flavors**, `standard` and [`development`](#development).

### Standard (default)

![Deployment](https://raw.githubusercontent.com/chainloop-dev/chainloop/main/docs/img/deployment.png)

The default deployment mode relies on external dependencies to be available in advance.

The Helm Chart in this mode includes

- Chainloop [Controlplane](https://github.com/chainloop-dev/chainloop/tree/main/app/controlplane)
- Chainloop [Artifact proxy](https://github.com/chainloop-dev/chainloop/tree/main/app/artifact-cas)
- A PostgreSQL dependency enabled by default

During installation, you'll need to provide

- Open ID Connect Identity Provider (IDp) settings i.e [Auth0 settings](https://auth0.com/docs/get-started/applications/application-settings#basic-information)
- Connection settings for a secrets storage backend, either [Hashicorp Vault](https://www.vaultproject.io/) or [AWS Secrets Manager](https://aws.amazon.com/secrets-manager)
- ECDSA (ES512) key-pair used for Controlplane to CAS Authentication

Instructions on how to create the ECDSA keypair can be found [here](#generate-a-ecdsa-key-pair).

#### Installation examples for standard mode

> **NOTE**: **We do not recommend passing nor storing sensitive data in plain text**. For production, please consider having your overrides encrypted with tools such as [Sops](https://github.com/mozilla/sops), [Helm Secrets](https://github.com/jkroepke/helm-secrets) or [Sealed Secrets](https://github.com/bitnami-labs/sealed-secrets).

Deploy Chainloop configured to talk to the bundled PostgreSQL an external OIDC IDp and a Vault instance.

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop \
    # Open ID Connect (OIDC)
    --set controlplane.auth.oidc.url=[OIDC URL] \
    --set controlplane.auth.oidc.clientID=[clientID] \
    --set controlplane.auth.oidc.clientSecret=[clientSecret] \
    # Secrets backend
    --set secretsBackend.vault.address="https://[vault address]:8200" \
    --set secretsBackend.vault.token=[token] \
    # Server Auth KeyPair
    --set casJWTPrivateKey="$(cat private.ec.key)" \
    --set casJWTPublicKey="$(cat public.pem)"
```

Deploy using AWS Secrets Manager instead of Vault

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop \
    # Open ID Connect (OIDC)
    # ...
    # Secrets backend
    --set secretsBackend.backend=awsSecretManager \
    --set secretsBackend.awsSecretManager.accessKey=[AWS ACCESS KEY ID] \
    --set secretsBackend.awsSecretManager.secretKey=[AWS SECRET KEY] \
    --set secretsBackend.awsSecretManager.region=[AWS region]\
    # Server Auth KeyPair
    # ...
```

or using GCP Secret Manager

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop \
    # Open ID Connect (OIDC)
    # ...
    # Secrets backend
    --set secretsBackend.backend=gcpSecretManager \
    --set secretsBackend.gcpSecretManager.projectId=[GCP Project ID] \
    --set secretsBackend.gcpSecretManager.serviceAccountKey=[GCP Auth KEY] \
    # Server Auth KeyPair
    # ...
```

or Azure KeyVault

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop \
    # Open ID Connect (OIDC)
    # ...
    # Secrets backend
    --set secretsBackend.backend=azureKeyVault \
    --set secretsBackend.azureKeyVault.tenantID=[AD tenant ID] \
    --set secretsBackend.azureKeyVault.clientID=[Service Principal ID] \
    --set secretsBackend.azureKeyVault.clientSecret=[Service Principal secret] \
    --set secretsBackend.azureKeyVault.vaultURI=[Azure KeyVault URI]
    # Server Auth KeyPair
    # ...
```

Connect to an external PostgreSQL database instead

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop \
    # Open ID Connect (OIDC)
    # ...
    # Secrets backend
    # ...
    # Server Auth KeyPair
    # ...
    # External DB setup
    --set postgresql.enabled=false \
    --set controlplane.externalDatabase.host=[DB_HOST] \
    --set controlplane.externalDatabase.user=[DB_USER] \
    --set controlplane.externalDatabase.password=[DB_PASSWORD] \
    --set controlplane.externalDatabase.database=[DB_NAME]
```

### Development

To provide an easy way to give Chainloop a try, this Helm Chart has an **opt-in development** mode that can be enabled with the flag `development=true`

> IMPORTANT: DO NOT USE THIS MODE IN PRODUCTION

![Deployment](https://raw.githubusercontent.com/chainloop-dev/chainloop/main/docs/img/deployment-dev.png)

The Helm Chart in this mode includes

- Chainloop [Controlplane](https://github.com/chainloop-dev/chainloop/tree/main/app/controlplane)
- Chainloop [Artifact proxy](https://github.com/chainloop-dev/chainloop/tree/main/app/artifact-cas)
- A PostgreSQL dependency enabled by default
- **A pre-configured Hashicorp Vault instance running in development mode (unsealed, in-memory, insecure)**
- **A pre-configured Dex OIDC instance.**

The pre-setup users configuration on the Chart include two users, the information is as follows:
```text
username: sarah@chainloop.local
password: password

username: john@chainloop.local
password: password
```

The overall OIDC configuration can be found at [dex-values.yaml](https://github.com/chainloop-dev/chainloop/blob/main/deployment/chainloop/charts/dex/values.yaml)

> **CAUTION**: Do not use this mode in production, for that, use the [standard mode](#standard-default) instead.

#### Installation examples for development mode

Deploy by leveraging built-in Vault and PostgreSQL instances

```console
helm install [RELEASE_NAME] oci://ghcr.io/chainloop-dev/charts/chainloop --set development=true
```

## AirGap and Relocation Support

This chart is compatible with relocation processes performed by the [Helm Relocation Plugin](https://github.com/vmware-labs/distribution-tooling-for-helm)

This is a two-step process (wrap -> unwrap)

- Pull all the container images and Helm chart and wrap them in an intermediate tarball.
- Unwrap the tarball and push container images, update the Helm Chart with new image references and push it to the target registry.

For example: to relocate to an Azure Container Registry

```sh
helm dt wrap oci://ghcr.io/chainloop-dev/charts/chainloop
# 🎉  Helm chart wrapped into "chainloop-1.77.0.wrap.tgz"

# Now you can take the tarball to an air-gapped environment and unwrap it like this
helm dt unwrap chainloop-1.77.0.wrap.tgz oci://chainloop.azurecr.io --yes
#  Unwrapping Helm chart "chainloop-1.77.0.wrap.tgz"
#    ✔  All images pushed successfully
#    ✔  Helm chart successfully pushed
#
# 🎉  Helm chart unwrapped successfully: You can use it now by running "helm install oci://chainloop.azurecr.io/chart/chainloop --generate-name"
```

## Upgrading

### Migrate to the shared control plane and CAS endpoints

#### What changes

Earlier versions of Chainloop exposed the control plane API and the CAS API on separate gRPC-only endpoints, for example `api.cp.<domain>` and `api.cas.<domain>`. These endpoints are deprecated. The `controlplane` and `cas` `ingressAPI` and `serviceAPI` settings are also deprecated.

Chainloop now uses one shared endpoint for each service, for example `cp.<domain>` and `cas.<domain>`. Each shared endpoint serves HTTP and native gRPC. See [Exposed endpoints](#exposed-endpoints).

To keep compatibility with existing deployments, the top-level value `useLegacyGRPCEndpoints` selects the endpoints that the clients use. The clients are the control plane connection to the CAS, and the `chainloop config save` command in the install notes (NOTES.txt):

- `true` (default for now): the clients use the deprecated gRPC-only endpoints (`ingressAPI`, `serviceAPI`). The behavior of your deployment does not change.
- `false`: the clients use the shared endpoints (`ingress`, `service`).

A future chart release changes the default to `false`. A later release removes the deprecated gRPC-only endpoints.

The chart continues to create the deprecated endpoints with both values: the Services always, and the Ingresses when `ingressAPI.enabled` is `true`. CLIs that you did not reconfigure continue to work.

You have two options when you upgrade an existing deployment.

#### Option 1: Migrate to the shared endpoints (recommended)

We recommend that you migrate before the default changes. Do these steps:

1. Enable the shared endpoints:
   - If you use an Ingress, set `controlplane.ingress` and `cas.ingress` with their hostnames, `tls: true` and a certificate source. `cas.ingress` is disabled by default. See [Enable a custom domain with TLS](#enable-a-custom-domain-with-tls).
   - If clients connect through a Service of type `NodePort` or `LoadBalancer`, copy these settings (`type`, node ports, load balancer settings) from `controlplane.serviceAPI` and `cas.serviceAPI` to `controlplane.service` and `cas.service`. The shared Services are of type `ClusterIP` by default.
2. Make sure that HTTP/2 works on the full path from the client to the pod for `cp.<domain>` and `cas.<domain>`. This includes all load balancers. If one hop changes the connection to HTTP/1.1, native gRPC clients such as the CLI fail.
3. If your values file sets custom annotations in `controlplane.ingressAPI.annotations` or `cas.ingressAPI.annotations`, move them to `controlplane.ingress.annotations` and `cas.ingress.annotations`.
4. Set `useLegacyGRPCEndpoints: false` at the top level of your values file. Then upgrade the release:

   ```yaml
   useLegacyGRPCEndpoints: false
   ```

5. Reconfigure each CLI that is already installed. An installed CLI keeps its saved addresses:

   ```bash
   chainloop config save --control-plane cp.<domain>:443 --artifact-cas cas.<domain>:443
   ```

   If the shared Ingresses do not use TLS, use port 80 and the `--insecure` flag. The install notes (NOTES.txt) show the command for your values.

#### Option 2: Enable the compatibility mode

If you cannot migrate now, set `useLegacyGRPCEndpoints: true` explicitly at the top level of your values file:

```yaml
useLegacyGRPCEndpoints: true
```

With this setting, the future change of the default does not change the endpoints of your clients. Migrate to the shared endpoints before a chart release removes the deprecated gRPC-only endpoints.

## How to guides

### CAS upload speeds are slow, what can I do?

Chainloop uses gRPC streaming to perform artifact uploads. This method is susceptible to being very slow on high latency scenarios. [#375](https://github.com/chainloop-dev/chainloop/issues/375)

To improve upload speeds, you need to increase [http2 flow control buffer](https://httpwg.org/specs/rfc7540.html#DisableFlowControl). This can be done in NGINX by setting the following annotation in the ingress resource.

```yaml
# Improve upload speed by adding client buffering used by http2 control-flows
nginx.ingress.kubernetes.io/client-body-buffer-size: "3M"

```

Note: For other reverse proxies, you'll need to find the equivalent configuration.

### Generate a ECDSA key-pair

An ECDSA key-pair is required to perform authentication between the control-plane and the Artifact CAS

You can generate both the private and public keys by running

```bash
# Private Key (private.ec.key)
openssl ecparam -name secp521r1 -genkey -noout -out private.ec.key
# Public Key (public.pem)
openssl ec -in private.ec.key -pubout -out public.pem
```

Then, you can either provide it in a custom `values.yaml` file override

```yaml
casJWTPrivateKey: |-
  -----BEGIN EC PRIVATE KEY-----
  REDACTED
  -----END EC PRIVATE KEY-----
casJWTPublicKey: |
  -----BEGIN PUBLIC KEY-----
  REDACTED
  -----END PUBLIC KEY-----
```

or as shown before, provide them as imperative inputs during Helm Install/Upgrade `--set casJWTPrivateKey="$(cat private.ec.key)"--set casJWTPublicKey="$(cat public.pem)"`

### Enable a custom domain with TLS

The control plane ingress serves HTTP, gRPC-Web, and native gRPC on the same hostname.
Its HTTP server routes each request, so these protocols can share an upstream HTTP/2 connection.
The existing gRPC ingress stays available, but it is deprecated. Existing clients can keep their current endpoints.
To test the shared endpoint, point a gRPC client to the control plane HTTP hostname on port 443.
To move the clients to the shared endpoints, see [Migrate to the shared control plane and CAS endpoints](#migrate-to-the-shared-control-plane-and-cas-endpoints).
The CAS shared endpoint mirrors the control plane (spec D-020): one standard HTTP listener dispatches each request, and native gRPC reaches the native transport through an in-process reverse proxy. `cas.ingress` is one catch-all route on the same hostname — one path `/` with an HTTP/2 (gRPC) upstream — so ByteStream uploads and downloads, browser downloads, and status probes share one Service port and one certificate, including mixed requests on one upstream connection.

The chart selects gRPC transport annotations from the pod TLS configuration. You can override them under `cas.ingress.annotations`. The upload body-size annotations keep their existing defaults.

Enable the shared endpoint with a `cas.ingress` block — for example:

```yaml
cas:
  ingress:
    enabled: true
    hostname: cas.example.com
    tls: true
    annotations:
      cert-manager.io/cluster-issuer: letsencrypt-prod
```

With `tls: true`, configure a certificate source — the cert-manager issuer annotation above, or a pre-created Secret named `cas.example.com-tls` — so the rendered Ingress references a Secret that exists.

`cas.ingress.enabled` defaults to `false`, so a setup that only copies the documented `cas.ingressAPI` block leaves the shared hostname disabled. Retain `cas.ingressAPI` only while the legacy gRPC endpoint is also required. `cas.serviceAPI`, and the control plane's connection to the legacy CAS endpoint keep their existing settings. CAS adds no gRPC-Web or Connect support. Deployed-controller qualification and the full streaming-performance evidence still need work. See the [experiment instructions](../../app/artifact-cas/README.md#shared-endpoint).

The chart configures HTTP/2 upstream traffic for these controllers:

- Community ingress-nginx: `controlplane.ingress.annotations` includes `nginx.ingress.kubernetes.io/backend-protocol: GRPC`.
  This uses HTTP/2 upstream for all requests, including ordinary HTTP routes.
  This setting also applies to `extraPaths`. Place other services that require HTTP/1 upstream in a separate Ingress.
- F5 NGINX Ingress Controller with NGINX or NGINX Plus: the same annotations include `nginx.org/grpc-services` and `nginx.org/http2: "true"`.
  For controller versions that require it, also enable `http2` in the controller ConfigMap.
  Native gRPC clients normally use TLS on the ingress. Plaintext client HTTP/2 needs controller configuration too.
- Traefik: `controlplane.service.annotations` includes `traefik.ingress.kubernetes.io/service.serversscheme: h2c`.

To enable pod TLS, provide each component with a Secret containing `tls.crt` and `tls.key`:

```yaml
controlplane:
  tls:
    existingSecret: cp-tls
cas:
  tls:
    existingSecret: cas-tls
```

With pod TLS enabled, direct HTTP clients must use HTTPS and direct gRPC clients must use TLS, whether or not an Ingress is enabled.
The legacy `tlsConfig.secret.name` setting is also supported; `tls.existingSecret` takes precedence when both are set.

The chart configures ingress-nginx, F5 NGINX, and Traefik to connect to the pods over TLS. Explicit annotation overrides take precedence.
Configure your ingress controller to trust the pod certificates. For other controllers or a Gateway, also configure TLS connections to the pods and certificate validation in your infrastructure.

Public TLS termination remains controlled by `ingress.tls` and `ingressAPI.tls`, independently of pod TLS.
When upgrading a deployment that already sets a pod TLS Secret for gRPC, the shared HTTP listener also switches to TLS. Direct clients of that listener must use TLS; HTTP requests must use HTTPS.

The NGINX gRPC module path supports the shared endpoint without path or content-type rules.
The regression suite checks that path with NGINX Open Source. It does not certify every controller or NGINX Plus release.
See the [F5 annotation reference](https://docs.nginx.com/nginx-ingress-controller/configuration/ingress-resources/advanced-configuration-with-annotations/) for controller requirements.

Enable the shared control plane ingress and the existing gRPC ingresses as needed.

See below an example of a `values.yaml` override

```yaml
controlplane:
  ingress:
    enabled: true
    hostname: cp.chainloop.dev

  ingressAPI:
    enabled: true
    hostname: api.cp.chainloop.dev

cas:
  ingressAPI:
  enabled: true
  hostname: api.cas.chainloop.dev
```

A complete setup that uses

- [NGINX as ingress Controller](https://kubernetes.github.io/ingress-nginx)
- [cert-manager](https://cert-manager.io/) as TLS provider

would look like

```yaml
controlplane:
  ingress:
    enabled: true
    tls: true
    ingressClassName: nginx
    hostname: cp.chainloop.dev
    annotations:
      nginx.ingress.kubernetes.io/backend-protocol: "GRPC"
      # This depends on your configured issuer
      cert-manager.io/cluster-issuer: "letsencrypt-prod"

  ingressAPI:
    enabled: true
    tls: true
    ingressClassName: nginx
    hostname: api.cp.chainloop.dev
    annotations:
      nginx.ingress.kubernetes.io/backend-protocol: "GRPC"
      cert-manager.io/cluster-issuer: "letsencrypt-prod"

cas:
  ingressAPI:
    enabled: true
    tls: true
    ingressClassName: nginx
    hostname: api.cas.chainloop.dev
    annotations:
      nginx.ingress.kubernetes.io/backend-protocol: "GRPC"
      cert-manager.io/cluster-issuer: "letsencrypt-prod"
      # limit the size of the files that go through the proxy
      # 0 means to not check the size of the request so we do not get 413 error.
      # For now we are going to set a limit on 100MB files
      # Even though we send data in chunks of 1MB, this size refers to all the data sent in the streaming connection
      nginx.ingress.kubernetes.io/proxy-body-size: "100m"
```

Remember, once you have set up your domain, make sure you use the [CLI pointing](#configure-chainloop-cli-to-point-to-your-instance) to it instead of the defaults.

### Connect to an external PostgreSQL database

```yaml
# Disable built-in DB
postgresql:
  enabled: false

# Provide with external connection
controlplane:
  externalDatabase:
    host: 1.2.3.4
    port: 5432
    user: chainloop
    password: [REDACTED]
    database: chainloop-controlplane-prod
```

Alternatively, if you are using [Google Cloud SQL](https://cloud.google.com/sql) and you are running Chainloop in Google Kubernetes Engine. You can connect instead via [a proxy](https://cloud.google.com/sql/docs/mysql/connect-kubernetes-engine#proxy)

This method can also be easily enabled in this chart by doing

```yaml
# Disable built-in DB
postgresql:
  enabled: false

# Provide with external connection
controlplane:
  sqlProxy:
    # Inject the proxy sidecar
    enabled: true
    ## @param controlplane.sqlProxy.connectionName Google Cloud SQL connection name
    connectionName: "my-sql-instance"
  # Then you'll need to configure your DB settings to use the proxy IP address
  externalDatabase:
    host: [proxy-sidecar-ip-address]
    port: 5432
    user: chainloop
    password: [REDACTED]
    database: chainloop-controlplane-prod
```

### Use AWS secrets manager

Instead of using [Hashicorp Vault](https://www.vaultproject.io/) (default), you can use [AWS Secrets Manager](https://aws.amazon.com/secrets-manager/) by adding these settings in your `values.yaml` file

```yaml
secretsBackend:
  backend: awsSecretManager
  awsSecretManager:
    accessKey: [KEY]
    secretKey: [SECRET]
    region: [REGION]
```

### Use GCP secret manager

Or [Google Cloud Secret Manager](https://cloud.google.com/secret-manager) with the following settings

```yaml
secretsBackend:
  backend: gcpSecretManager
  gcpSecretManager:
    projectId: [PROJECT_ID]
    serviceAccountKey: [KEY]
```

### Use Azure KeyVault

[Azure KeyVault](https://azure.microsoft.com/en-us/products/key-vault/) is also supported

```yaml
secretsBackend:
  backend: azureKeyVault
  azureKeyVault:
    tenantID: [TENANT_ID] # Active Directory Tenant ID
    clientID: [CLIENT_ID] # Registered application / service principal client ID
    clientSecret: [CLIENT_SECRET] # Service principal client secret
    vaultURI: [VAULT URI] # Azure Key Vault URL

```

### Deploy in keyless mode with file-based CA

You can enable keyless signing mode by providing a custom Certificate Authority.
For example, these commands generate a self-signed certificate with an RSA private key of length 4096 and AES256 encryption with a validity of 365 days:

```bash
> openssl genrsa -aes256 -out ca.key 4096
...
> openssl req -new -x509 -sha256 -key ca.key -out ca.crt -addext "basicConstraints=CA:TRUE" --addext "keyUsage=keyCertSign, cRLSign" -days 365
...
```

Then you can configure your deployment values with:

```yaml
controlplane:
  keylessSigning:
    enabled: true
    backends:
      - issuer: true
        type: fileCA
        fileCA:
          cert: |
            -----BEGIN CERTIFICATE-----
            ...
            -----END CERTIFICATE-----
          key: |
            -----BEGIN ENCRYPTED PRIVATE KEY-----
            ...
            -----END ENCRYPTED PRIVATE KEY-----
          keyPass: "REDACTED"
```

### Configure a Timestamp Authority for attestation timestamping

If configured, the TSA will be used in all attestations to generate a timestamped signature.
```yaml
controlplane:
    timestampAuthorities:
      - issuer: true
        url: https://freetsa.org/tsr
        certChain: |
          -----BEGIN CERTIFICATE-----
          -----END CERTIFICATE-----

          -----BEGIN CERTIFICATE-----
          -----END CERTIFICATE-----
```
Timestamped attestations will be verified against the root material of the TSA, ensuring that any attempt to tamper with it will be detected.

### Match OIDC logins to Chainloop accounts

Chainloop works with any OpenID Connect provider, for example Microsoft Entra ID (Azure AD), Auth0, Okta, Keycloak, Google, or Dex. The first login links the identity of the user in the provider (issuer and subject) to an account. The next logins use this link, so a change of email in the provider does not change the account.

After an upgrade from a version without these links, each account is linked at its next login.

The first login of an identity finds the account by email, or creates it. Chainloop uses `preferred_username` if it is an email, or else `email`. An account has one identity for each provider. If a broker such as Auth0 gives a user different subjects, for example one for Google and one for a password, only the first one that logs in is linked and the others are refused. The control plane logs the reason of each refused login.

#### Require verified emails

We recommend to set `controlplane.auth.oidc.requireEmailVerified` to `true` if your provider sends the `email_verified` claim. Then a login needs a verified email, and Chainloop uses only `email` to find the account.

| Provider | `requireEmailVerified` |
| --- | --- |
| Auth0, Google, Okta, Dex | Enable it. In Auth0, check first that your enterprise connections report verified emails |
| Keycloak | Enable it. With LDAP or another identity provider, turn on "Trust Email" first |
| Microsoft Entra ID (Azure AD) | Do not enable it. Entra does not send the claim, and all the logins would be refused |
| Other providers | Enable it if the ID token has `email_verified: true` |

#### Provider subjects

The provider must give each user a stable and unique subject. Dex static users with no `userID` all have the same subject, so Chainloop does not link them and matches them by email at each login. Set a `userID` for each one.

### Insert custom Certificate Authorities (CAs)

In some scenarios, you might want to add custom Certificate Authorities to the Chainloop deployment. Like in the instance where your OIDC provider uses a self-signed certificate. To do so, add the PEM-encoded CA certificate to the `customCAs` list in either `controlplane` or `cas` sections, in your `values.yaml` file like in the example below.

```yaml
  customCAs:
    - |-
      -----BEGIN CERTIFICATE-----
      MIIFmDCCA4CgAwIBAgIQU9C87nMpOIFKYpfvOHFHFDANBgkqhkiG9w0BAQsFADBm
      BhMCVVMxMzAxBgNVBAoTKihTVEFHSU5HKSBJbnRlcm5ldCBTZWN1cml0eSBSZXNl
      REDACTED
      5CunuvCXmEQJHo7kGcViT7sETn6Jz9KOhvYcXkJ7po6d93A/jy4GKPIPnsKKNEmR
      7DiA+/9Qdp9RBWJpTS9i/mDnJg1xvo8Xz49mrrgfmcAXTCJqXi24NatI3Oc=
      -----END CERTIFICATE-----
```

### Send exceptions to Sentry

You can configure different sentry projects for both the controlplane and the artifact CAS

```yaml
# for controlplane
controlplane:
  ...
  sentry:
    enabled: true
    dsn: [your secret sentry project DSN URL]
    environment: production
# Artifact CAS
cas:
  ...
  sentry:
    enabled: true
    dsn: [your secret sentry project DSN URL]
    environment: production
```

### Enable Prometheus Monitoring in GKE

Chainloop exposes Prometheus compatible `/metrics` endpoints that can be easily scraped by a Prometheus data collector Server.

Google Cloud has a [managed Prometheus offering](https://cloud.google.com/stackdriver/docs/managed-prometheus/setup-managed) that could be easily enabled by setting `--set GKEMonitoring.enabled=true`. This will inject the required `PodMonitoring` custom resources.

### Configure Chainloop CLI to point to your instance

Once you have your instance of Chainloop deployed, you need to configure the [CLI](https://github.com/chainloop-dev/chainloop/releases) to point to both the CAS and the Control plane gRPC APIs like this. The install notes of the chart (NOTES.txt) show this command with the endpoints that `useLegacyGRPCEndpoints` selects. See [Migrate to the shared control plane and CAS endpoints](#migrate-to-the-shared-control-plane-and-cas-endpoints).

```bash
chainloop config save \
  --control-plane my-controlplane.acme.com:443 \
  --artifact-cas cas.acme.com:443
```

### Use the built-in Dex Instance in development mode

In development mode, a Dex instance is deployed by default, to use it, you need configure it in the `values.yaml` file like this:

> **CAUTION**: Do not use this mode in production, for that, deploy in [standard mode](#standard-default) and connect your OIDC provider.

```yaml
# Yes, dex.dex, since we are overriding the dex section in the dex subchart
dex:
  dex:
    # Point to the [controlplane http ingress]/auth/callback
    redirectURL: https://[your controlplane hostname]/auth/callback
    # Expose the dex instance to the outside world
    ingress:
      enabled: true
      tls: true
      hostname: [your dex hostname]
```

Once done, you can access with [two predefined users](https://github.com/chainloop-dev/chainloop/blob/0b165fa27d1973be55422065bd25efee95c5db9b/deployment/chainloop/charts/dex/values.yaml#L48), but is highly recommended to change those users to your own.

## Parameters

### Global parameters

| Name                                                  | Description                                                                                                                                                                                                                                                                                                                                                                                                                            | Value   |
| ----------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `global.imageRegistry`                                | Global Docker image registry                                                                                                                                                                                                                                                                                                                                                                                                           | `""`    |
| `global.imagePullSecrets`                             | Global Docker registry secret names as an array                                                                                                                                                                                                                                                                                                                                                                                        | `[]`    |
| `global.compatibility.openshift.adaptSecurityContext` | Adapt the securityContext sections of the deployment to make them compatible with Openshift restricted-v2 SCC: remove runAsUser, runAsGroup and fsGroup and let the platform use their allowed default IDs. Possible values: auto (apply if the detected running cluster is Openshift), force (perform the adaptation always), disabled (do not perform adaptation)                                                                    | `auto`  |
| `development`                                         | Deploys Chainloop pre-configured FOR DEVELOPMENT ONLY. It includes a Vault instance in development mode and pre-configured authentication certificates and passphrases                                                                                                                                                                                                                                                                 | `false` |
| `useLegacyGRPCEndpoints`                              | Give the clients the deprecated gRPC-only control plane and CAS endpoints (`ingressAPI`, `serviceAPI`) instead of the shared endpoints (`ingress`, `service`). This applies to the control plane connection to the CAS and to the CLI configuration in the install notes (NOTES.txt). Set it to false to use the shared endpoints. A later release changes the default to false. The chart keeps the deprecated Services in both modes | `true`  |

### Common parameters

| Name                | Description                                       | Value |
| ------------------- | ------------------------------------------------- | ----- |
| `kubeVersion`       | Override Kubernetes version                       | `""`  |
| `commonAnnotations` | Annotations to add to all deployed objects        | `{}`  |
| `commonLabels`      | Labels to add to all deployed objects             | `{}`  |
| `extraDeploy`       | Array of extra objects to deploy with the release | `[]`  |

### Secrets Backend

| Name                                                | Description                                                                               | Value       |
| --------------------------------------------------- | ----------------------------------------------------------------------------------------- | ----------- |
| `secretsBackend.backend`                            | Secrets backend type ("vault", "awsSecretManager" or "gcpSecretManager", "azureKeyVault") | `vault`     |
| `secretsBackend.secretPrefix`                       | Prefix that will be pre-pended to all secrets in the storage backend                      | `chainloop` |
| `secretsBackend.vault.address`                      | Vault address                                                                             |             |
| `secretsBackend.vault.token`                        | Vault authentication token                                                                |             |
| `secretsBackend.awsSecretManager.accessKey`         | AWS Access KEY ID                                                                         |             |
| `secretsBackend.awsSecretManager.secretKey`         | AWS Secret Key                                                                            |             |
| `secretsBackend.awsSecretManager.region`            | AWS Secrets Manager Region                                                                |             |
| `secretsBackend.gcpSecretManager.projectId`         | GCP Project ID                                                                            |             |
| `secretsBackend.gcpSecretManager.serviceAccountKey` | GCP Auth Key                                                                              |             |
| `secretsBackend.azureKeyVault.tenantID`             | Active Directory Tenant ID                                                                |             |
| `secretsBackend.azureKeyVault.clientID`             | Registered application / service principal client ID                                      |             |
| `secretsBackend.azureKeyVault.clientSecret`         | Service principal client secret                                                           |             |
| `secretsBackend.azureKeyVault.vaultURI`             | Azure Key Vault URL                                                                       |             |

### Authentication

| Name               | Description                                                           | Value |
| ------------------ | --------------------------------------------------------------------- | ----- |
| `casJWTPrivateKey` | ECDSA (ES512) private key used for Controlplane to CAS Authentication | `""`  |
| `casJWTPublicKey`  | ECDSA (ES512) public key                                              | `""`  |

### Control Plane

| Name                                           | Description                                                                                                                                                                                                                                                    | Value             |
| ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------- |
| `controlplane.replicaCount`                    | Number of replicas                                                                                                                                                                                                                                             | `2`               |
| `controlplane.image.registry`                  | Image registry                                                                                                                                                                                                                                                 | `REGISTRY_NAME`   |
| `controlplane.image.repository`                | Image repository                                                                                                                                                                                                                                               | `REPOSITORY_NAME` |
| `controlplane.attestations`                    | Attestation processing configuration                                                                                                                                                                                                                           |                   |
| `controlplane.attestations.workflowRunExpirationWindow` | Maximum age of an unfinished workflow run before it is marked as expired. Use seconds with an "s" suffix, for example "3600s". Units such as "1h" are not supported | `3600s`              |
| `controlplane.attestations.workflowRunExpirationCheckInterval` | Interval between checks for unfinished workflow runs. Use seconds with an "s" suffix, for example "60s". Units such as "1m" are not supported | `60s`              |
| `controlplane.containerPorts.http`             | controlplane HTTP container port                                                                                                                                                                                                                               | `8000`            |
| `controlplane.containerPorts.grpc`             | controlplane gRPC container port                                                                                                                                                                                                                               | `9000`            |
| `controlplane.containerPorts.metrics`          | controlplane prometheus metrics container port                                                                                                                                                                                                                 | `5000`            |
| `controlplane.enableProfiler`                  | Enable pprof profiling on port 6060                                                                                                                                                                                                                            | `false`           |
| `controlplane.tls.existingSecret`              | Secret with tls.crt and tls.key for both listeners. Direct clients must use TLS. Public Ingress TLS termination remains separate. The legacy tlsConfig.secret.name value is also supported. | `""`              |
| `controlplane.pluginsDir`                      | Directory where to look for plugins                                                                                                                                                                                                                            | `/plugins`        |
| `controlplane.pluginsNetworkPolicy`            | Outbound network policy for the plugins that accept an arbitrary target URL, currently the generic webhook and Dependency-Track plugins. Plugins whose destination is a known public service, such as the Slack and Discord webhooks, always refuse non-public destinations. |                   |
| `controlplane.pluginsNetworkPolicy.blockPrivateTargets` | Refuse requests to destinations that are not publicly routable, such as loopback, private ranges and cloud metadata endpoints                                                                                                                                  | `false`           |
| `controlplane.federatedAuthentication`         | Enable federated authentication during attestation process                                                                                                                                                                                                     |                   |
| `controlplane.federatedAuthentication.enabled` | Enable federated authentication                                                                                                                                                                                                                                | `false`           |
| `controlplane.federatedAuthentication.url`     | URL of the federated authentication endpoint                                                                                                                                                                                                                   | `""`              |
| `controlplane.allowedCallbackOrigins`          | Additional HTTP(S) origins (http(s)://host[:port]) the OIDC login callback may redirect to, on top of the control plane external URL and the dashboard UI URL. Matched exactly, other schemes, wildcards and paths are rejected at startup                     | `[]`              |
| `controlplane.nats`                            | optional NATS configuration for events publishing.                                                                                                                                                                                                             |                   |
| `controlplane.nats.enabled`                    | Enable events publishing through a Nats stream                                                                                                                                                                                                                 | `false`           |
| `controlplane.nats.host`                       | NATS Host                                                                                                                                                                                                                                                      | `""`              |
| `controlplane.nats.port`                       | NATS Port                                                                                                                                                                                                                                                      | `4222`            |
| `controlplane.nats.token`                      | NATS Client authentication token                                                                                                                                                                                                                               | `""`              |
| `controlplane.onboarding.name`                 | Name of the organization to onboard                                                                                                                                                                                                                            |                   |
| `controlplane.onboarding.role`                 | Role of the organization to onboard                                                                                                                                                                                                                            |                   |
| `controlplane.prometheus_org_metrics`          | List of organizations to expose metrics for using Prometheus                                                                                                                                                                                                   |                   |
| `controlplane.policy_providers`                | List of endpoints providing external policies                                                                                                                                                                                                                  |                   |
| `controlplane.migration.image.registry`        | Image registry                                                                                                                                                                                                                                                 | `REGISTRY_NAME`   |
| `controlplane.migration.image.repository`      | Image repository                                                                                                                                                                                                                                               | `REPOSITORY_NAME` |
| `controlplane.migration.ssl`                   | Connect to the database using SSL (required fro AWS RDS, etc)                                                                                                                                                                                                  | `false`           |

### Control Plane Database

| Name                                         | Description                                                                                           | Value  |
| -------------------------------------------- | ----------------------------------------------------------------------------------------------------- | ------ |
| `controlplane.externalDatabase`              | External PostgreSQL configuration. These values are only used when postgresql.enabled is set to false |        |
| `controlplane.externalDatabase.host`         | Database host                                                                                         | `""`   |
| `controlplane.externalDatabase.port`         | Database port number                                                                                  | `5432` |
| `controlplane.externalDatabase.user`         | Non-root username                                                                                     | `""`   |
| `controlplane.externalDatabase.database`     | Database name                                                                                         | `""`   |
| `controlplane.externalDatabase.password`     | Password for the non-root username                                                                    | `""`   |
| `controlplane.externalDatabase.maxOpenConns` | Maximum number of open connections to the database. Default: max(4, num_cpus)                         |        |
| `controlplane.externalDatabase.minOpenConns` | Min number of connections. Default: 0                                                                 |        |
| `controlplane.externalDatabase.maxIdleTime`  | Max time a connection may be idle, in seconds with an "s" suffix (for example "300s"). Leave unset for no idle limit |        |

### Control Plane Authentication

| Name                                         | Description                                                                                            | Value |
| -------------------------------------------- | ------------------------------------------------------------------------------------------------------ | ----- |
| `controlplane.auth.passphrase`               | Passphrase used to sign the Auth Tokens generated by the controlplane. Leave empty for auto-generation | `""`  |
| `controlplane.auth.oidc.url`                 | Full authentication path, it should match the issuer URL of the Identity provider (IDp)                | `""`  |
| `controlplane.auth.oidc.clientID`            | OIDC IDp clientID                                                                                      | `""`  |
| `controlplane.auth.oidc.clientSecret`        | OIDC IDp clientSecret                                                                                  | `""`  |
| `controlplane.auth.oidc.loginURLOverride`    | Optional OIDC login URL override, useful to point to custom login pages                                |       |
| `controlplane.auth.oidc.externalURL`         | Optional External URL for the controlplane to the outside world                                        |       |
| `controlplane.auth.oidc.requireEmailVerified` | Recommended. Require the email_verified claim to be true in each login. Enable it if the IDp sends the claim (Auth0, Google, Okta, Keycloak, Dex). Do not enable it for Microsoft Entra ID, which does not send it |       |
| `controlplane.auth.allowList.rules`          | List of domains or emails to allow                                                                     |       |
| `controlplane.auth.allowList.selectedRoutes` | List of selected routes to allow. If not set it applies to all routes                                  |       |
| `controlplane.auth.allowList.customMessage`  | Custom message to display when a user is not allowed                                                   |       |
| `controlplane.auth.allowLegacyLoginCallback` | Whether a login from a client that does not use the login code exchange still receives the session token in the callback URL. Allowed when not set. Set it to false to require the code exchange |       |

### Control Plane Networking

| Name                                               | Description                                                                                                                               | Value                    |
| -------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| `controlplane.service.type`                        | Service type                                                                                                                              | `ClusterIP`              |
| `controlplane.service.ports.http`                  | controlplane service HTTP port                                                                                                            | `80`                     |
| `controlplane.service.ports.https`                 | controlplane service HTTPS port                                                                                                           | `443`                    |
| `controlplane.service.nodePorts.http`              | Node port for HTTP                                                                                                                        | `""`                     |
| `controlplane.service.nodePorts.https`             | Node port for HTTPS                                                                                                                       | `""`                     |
| `controlplane.service.clusterIP`                   | controlplane service Cluster IP                                                                                                           | `""`                     |
| `controlplane.service.loadBalancerIP`              | controlplane service Load Balancer IP                                                                                                     | `""`                     |
| `controlplane.service.loadBalancerSourceRanges`    | controlplane service Load Balancer sources                                                                                                | `[]`                     |
| `controlplane.service.externalTrafficPolicy`       | controlplane service external traffic policy                                                                                              | `Cluster`                |
| `controlplane.service.annotations`                 | Annotations for the shared HTTP and gRPC service. Traefik uses h2c or HTTPS to match shared listener TLS.                                 | See values.yaml          |
| `controlplane.service.extraPorts`                  | Extra ports to expose in controlplane service (normally used with the `sidecars` value)                                                   | `[]`                     |
| `controlplane.service.sessionAffinity`             | Control where client requests go, to the same pod or round-robin                                                                          | `None`                   |
| `controlplane.service.sessionAffinityConfig`       | Additional settings for the sessionAffinity                                                                                               | `{}`                     |
| `controlplane.serviceAPI.type`                     | Deprecated gRPC-only Service type. Use the shared `controlplane.service` and set `useLegacyGRPCEndpoints` to false                        | `ClusterIP`              |
| `controlplane.serviceAPI.ports.http`               | controlplane service HTTP port                                                                                                            | `80`                     |
| `controlplane.serviceAPI.ports.https`              | controlplane service HTTPS port                                                                                                           | `443`                    |
| `controlplane.serviceAPI.nodePorts.http`           | Node port for HTTP                                                                                                                        | `""`                     |
| `controlplane.serviceAPI.nodePorts.https`          | Node port for HTTPS                                                                                                                       | `""`                     |
| `controlplane.serviceAPI.clusterIP`                | controlplane service Cluster IP                                                                                                           | `""`                     |
| `controlplane.serviceAPI.loadBalancerIP`           | controlplane service Load Balancer IP                                                                                                     | `""`                     |
| `controlplane.serviceAPI.loadBalancerSourceRanges` | controlplane service Load Balancer sources                                                                                                | `[]`                     |
| `controlplane.serviceAPI.externalTrafficPolicy`    | controlplane service external traffic policy                                                                                              | `Cluster`                |
| `controlplane.serviceAPI.annotations`              | Additional custom annotations for controlplane service                                                                                    |                          |
| `controlplane.serviceAPI.extraPorts`               | Extra ports to expose in controlplane service (normally used with the `sidecars` value)                                                   | `[]`                     |
| `controlplane.serviceAPI.sessionAffinity`          | Control where client requests go, to the same pod or round-robin                                                                          | `None`                   |
| `controlplane.serviceAPI.sessionAffinityConfig`    | Additional settings for the sessionAffinity                                                                                               | `{}`                     |
| `controlplane.ingress.enabled`                     | Enable the shared HTTP, gRPC-Web and native gRPC ingress for controlplane                                                                 | `false`                  |
| `controlplane.ingress.pathType`                    | Ingress path type                                                                                                                         | `ImplementationSpecific` |
| `controlplane.ingress.hostname`                    | Default host for the ingress record                                                                                                       | `cp.dev.local`           |
| `controlplane.ingress.ingressClassName`            | IngressClass that will be be used to implement the Ingress (Kubernetes 1.18+)                                                             | `""`                     |
| `controlplane.ingress.path`                        | Default path for the ingress record                                                                                                       | `/`                      |
| `controlplane.ingress.annotations`                 | Annotations for the shared ingress. NGINX uses HTTP/2 upstream. Add cert-manager annotations here.                                        | See values.yaml          |
| `controlplane.ingress.tls`                         | Enable TLS configuration for the host defined at `controlplane.ingress.hostname` parameter                                                | `false`                  |
| `controlplane.ingress.selfSigned`                  | Create a TLS secret for this ingress record using self-signed certificates generated by Helm                                              | `false`                  |
| `controlplane.ingress.extraHosts`                  | An array with additional hostname(s) to be covered with the ingress record                                                                | `[]`                     |
| `controlplane.ingress.extraPaths`                  | An array with additional arbitrary paths that may need to be added to the ingress under the main host                                     | `[]`                     |
| `controlplane.ingress.extraTls`                    | TLS configuration for additional hostname(s) to be covered with this ingress record                                                       | `[]`                     |
| `controlplane.ingress.secrets`                     | Custom TLS certificates as secrets                                                                                                        | `[]`                     |
| `controlplane.ingress.extraRules`                  | Additional rules to be covered with this ingress record                                                                                   | `[]`                     |
| `controlplane.ingressAPI.enabled`                  | Enable the deprecated gRPC-only ingress for controlplane. Use the shared `controlplane.ingress` and set `useLegacyGRPCEndpoints` to false | `false`                  |
| `controlplane.ingressAPI.pathType`                 | Ingress path type                                                                                                                         | `ImplementationSpecific` |
| `controlplane.ingressAPI.hostname`                 | Default host for the ingress record                                                                                                       | `api.cp.dev.local`       |
| `controlplane.ingressAPI.ingressClassName`         | IngressClass that will be be used to implement the Ingress (Kubernetes 1.18+)                                                             | `""`                     |
| `controlplane.ingressAPI.path`                     | Default path for the ingress record                                                                                                       | `/`                      |
| `controlplane.ingressAPI.annotations`              | Additional annotations for the Ingress resource. To enable certificate autogeneration, place here your cert-manager annotations.          |                          |
| `controlplane.ingressAPI.tls`                      | Enable TLS configuration for the host defined at `controlplane.ingress.hostname` parameter                                                | `false`                  |
| `controlplane.ingressAPI.selfSigned`               | Create a TLS secret for this ingress record using self-signed certificates generated by Helm                                              | `false`                  |
| `controlplane.ingressAPI.extraHosts`               | An array with additional hostname(s) to be covered with the ingress record                                                                | `[]`                     |
| `controlplane.ingressAPI.extraPaths`               | An array with additional arbitrary paths that may need to be added to the ingress under the main host                                     | `[]`                     |
| `controlplane.ingressAPI.extraTls`                 | TLS configuration for additional hostname(s) to be covered with this ingress record                                                       | `[]`                     |
| `controlplane.ingressAPI.secrets`                  | Custom TLS certificates as secrets                                                                                                        | `[]`                     |
| `controlplane.ingressAPI.extraRules`               | Additional rules to be covered with this ingress record                                                                                   | `[]`                     |

### Controlplane Misc

| Name                                                             | Description                                                                                                                                                                                                                                         | Value            |
| ---------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------- |
| `controlplane.resourcesPreset`                                   | Set init container resources according to one common preset (allowed values: none, nano, small, medium, large, xlarge, 2xlarge). This is ignored if volumePermissions.resources is set (volumePermissions.resources is recommended for production). | `micro`          |
| `controlplane.resources`                                         | Set controlplane container requests and limits for different resources like CPU or memory (essential for production workloads)                                                                                                                      | `{}`             |
| `controlplane.podSecurityContext.enabled`                        | Enable controlplane pods' Security Context                                                                                                                                                                                                          | `true`           |
| `controlplane.podSecurityContext.fsGroupChangePolicy`            | Set filesystem group change policy for controlplane pods                                                                                                                                                                                            | `Always`         |
| `controlplane.podSecurityContext.sysctls`                        | Set kernel settings using the sysctl interface for controlplane pods                                                                                                                                                                                | `[]`             |
| `controlplane.podSecurityContext.supplementalGroups`             | Set filesystem extra groups for controlplane pods                                                                                                                                                                                                   | `[]`             |
| `controlplane.podSecurityContext.fsGroup`                        | Set fsGroup in controlplane pods' Security Context                                                                                                                                                                                                  | `1001`           |
| `controlplane.containerSecurityContext.enabled`                  | Enabled controlplane container' Security Context                                                                                                                                                                                                    | `true`           |
| `controlplane.containerSecurityContext.seLinuxOptions`           | Set SELinux options in controlplane container                                                                                                                                                                                                       | `{}`             |
| `controlplane.containerSecurityContext.runAsUser`                | Set runAsUser in controlplane container' Security Context                                                                                                                                                                                           | `1001`           |
| `controlplane.containerSecurityContext.runAsGroup`               | Set runAsGroup in controlplane container' Security Context                                                                                                                                                                                          | `1001`           |
| `controlplane.containerSecurityContext.runAsNonRoot`             | Set runAsNonRoot in controlplane container' Security Context                                                                                                                                                                                        | `true`           |
| `controlplane.containerSecurityContext.readOnlyRootFilesystem`   | Set readOnlyRootFilesystem in controlplane container' Security Context                                                                                                                                                                              | `true`           |
| `controlplane.containerSecurityContext.privileged`               | Set privileged in controlplane container' Security Context                                                                                                                                                                                          | `false`          |
| `controlplane.containerSecurityContext.allowPrivilegeEscalation` | Set allowPrivilegeEscalation in controlplane container' Security Context                                                                                                                                                                            | `false`          |
| `controlplane.containerSecurityContext.capabilities.drop`        | List of capabilities to be dropped in controlplane container                                                                                                                                                                                        | `["ALL"]`        |
| `controlplane.containerSecurityContext.seccompProfile.type`      | Set seccomp profile in controlplane container                                                                                                                                                                                                       | `RuntimeDefault` |
| `controlplane.sentry.enabled`                                    | Enable sentry.io alerting                                                                                                                                                                                                                           | `false`          |
| `controlplane.sentry.dsn`                                        | DSN endpoint                                                                                                                                                                                                                                        | `""`             |
| `controlplane.sentry.environment`                                | Environment tag                                                                                                                                                                                                                                     | `production`     |

### Keyless signing configuration

| Name                                                                   | Description                                                                                   | Value   |
| ---------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | ------- |
| `controlplane.keylessSigning.enabled`                                  | Activates or deactivates the feature                                                          | `false` |
| `controlplane.keylessSigning.forceVerification`                        | Requires every attestation to be signed with keyless signing and verified. Set it to false to also accept attestations signed with other methods, for example cosign keys or KMS | `true`  |
| `controlplane.keylessSigning.backends[0].issuer`                       | Whether this backend should be used to issue new certificates. Only one can be set at a time. |         |
| `controlplane.keylessSigning.backends[0].type`                         | backend type. Only "fileCA" and "ejbcaCA" are supported                                       |         |
| `controlplane.keylessSigning.backends[0].fileCA.cert`                  | The PEM-encoded certificate of the file based CA                                              |         |
| `controlplane.keylessSigning.backends[0].fileCA.key`                   | The PEM-encoded private key of the file based CA                                              |         |
| `controlplane.keylessSigning.backends[0].fileCA.keyPass`               | The secret key pass                                                                           |         |
| `controlplane.keylessSigning.backends[1].type`                         | backend type. Only "fileCA" and "ejbcaCA" are supported                                       |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.serverURL`            | The url of the EJBCA service ("https://host/ejbca")                                           |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.clientKey`            | PEM-encoded the private key for EJBCA cert authentication                                     |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.clientCert`           | PEM-encoded certificate for EJBCA cert authentication                                         |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.caCert`               | PEM-encoded certificate of the root CA                                                        |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.certProfileName`      | Name of the certificate profile to use in EJBCA                                               |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.endEntityProfileName` | Name of the Entity Profile to use in EJBCA                                                    |         |
| `controlplane.keylessSigning.backends[1].ejbcaCA.caName`               | Name of the CA issuer to use in EJBCA                                                         |         |

### Timestamp authorities

| Name                                             | Description                                                        | Value |
| ------------------------------------------------ | ------------------------------------------------------------------ | ----- |
| `controlplane.timestampAuthorities[0].issuer`    | whether this TSA should be used for signing (only one at a time)   |       |
| `controlplane.timestampAuthorities[0].url`       | the TSA service URL                                                |       |
| `controlplane.timestampAuthorities[0].certChain` | PEM encoded certificate chain (from leaf to root) for verification |       |

### Other settings

| Name                                                   | Description                                                                                                                                                              | Value           |
| ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------- |
| `controlplane.customCAs`                               | List of custom CA certificates content                                                                                                                                   | `[]`            |
| `controlplane.automountServiceAccountToken`            | Mount Service Account token in controlplane pods                                                                                                                         | `false`         |
| `controlplane.hostAliases`                             | controlplane pods host aliases                                                                                                                                           | `[]`            |
| `controlplane.deploymentAnnotations`                   | Annotations for controlplane deployment                                                                                                                                  | `{}`            |
| `controlplane.podAnnotations`                          | Annotations for controlplane pods                                                                                                                                        | `{}`            |
| `controlplane.podLabels`                               | Extra labels for controlplane pods                                                                                                                                       | `{}`            |
| `controlplane.podAffinityPreset`                       | Pod affinity preset. Ignored if `controlplane.affinity` is set. Allowed values: `soft` or `hard`                                                                         | `""`            |
| `controlplane.podAntiAffinityPreset`                   | Pod anti-affinity preset. Ignored if `controlplane.affinity` is set. Allowed values: `soft` or `hard`                                                                    | `soft`          |
| `controlplane.nodeAffinityPreset.type`                 | Node affinity preset type. Ignored if `controlplane.affinity` is set. Allowed values: `soft` or `hard`                                                                   | `""`            |
| `controlplane.nodeAffinityPreset.key`                  | Node label key to match. Ignored if `controlplane.affinity` is set                                                                                                       | `""`            |
| `controlplane.nodeAffinityPreset.values`               | Node label values to match. Ignored if `controlplane.affinity` is set                                                                                                    | `[]`            |
| `controlplane.affinity`                                | Affinity for controlplane pods assignment                                                                                                                                | `{}`            |
| `controlplane.nodeSelector`                            | Node labels for controlplane pods assignment                                                                                                                             | `{}`            |
| `controlplane.tolerations`                             | Tolerations for controlplane pods assignment                                                                                                                             | `[]`            |
| `controlplane.updateStrategy.type`                     | controlplane deployment strategy type                                                                                                                                    | `RollingUpdate` |
| `controlplane.priorityClassName`                       | controlplane pods' priorityClassName                                                                                                                                     | `""`            |
| `controlplane.topologySpreadConstraints`               | Topology Spread Constraints for controlplane pod assignment spread across your cluster among failure-domains                                                             | `[]`            |
| `controlplane.schedulerName`                           | Name of the k8s scheduler (other than default) for controlplane pods                                                                                                     | `""`            |
| `controlplane.terminationGracePeriodSeconds`           | Seconds controlplane pods need to terminate gracefully                                                                                                                   | `""`            |
| `controlplane.lifecycleHooks`                          | for controlplane containers to automate configuration before or after startup                                                                                            | `{}`            |
| `controlplane.extraEnvVars`                            | Array with extra environment variables to add to controlplane containers                                                                                                 | `[]`            |
| `controlplane.extraEnvVarsCM`                          | Name of existing ConfigMap containing extra env vars for controlplane containers                                                                                         | `""`            |
| `controlplane.extraEnvVarsSecret`                      | Name of existing Secret containing extra env vars for controlplane containers                                                                                            | `""`            |
| `controlplane.extraVolumes`                            | Optionally specify extra list of additional volumes for the controlplane pods                                                                                            | `[]`            |
| `controlplane.extraVolumeMounts`                       | Optionally specify extra list of additional volumeMounts for the controlplane containers                                                                                 | `[]`            |
| `controlplane.sidecars`                                | Add additional sidecar containers to the controlplane pods                                                                                                               | `[]`            |
| `controlplane.initContainers`                          | Add additional init containers to the controlplane pods                                                                                                                  | `[]`            |
| `controlplane.pdb.create`                              | Enable/disable a Pod Disruption Budget creation                                                                                                                          | `true`          |
| `controlplane.pdb.minAvailable`                        | Minimum number/percentage of pods that should remain scheduled                                                                                                           | `""`            |
| `controlplane.pdb.maxUnavailable`                      | Maximum number/percentage of pods that may be made unavailable. Defaults to `1` if both `controlplane.pdb.minAvailable` and `controlplane.pdb.maxUnavailable` are empty. | `""`            |
| `controlplane.autoscaling.vpa.enabled`                 | Enable VPA for controlplane pods                                                                                                                                         | `false`         |
| `controlplane.autoscaling.vpa.annotations`             | Annotations for VPA resource                                                                                                                                             | `{}`            |
| `controlplane.autoscaling.vpa.controlledResources`     | VPA List of resources that the vertical pod autoscaler can control. Defaults to cpu and memory                                                                           | `[]`            |
| `controlplane.autoscaling.vpa.maxAllowed`              | VPA Max allowed resources for the pod                                                                                                                                    | `{}`            |
| `controlplane.autoscaling.vpa.minAllowed`              | VPA Min allowed resources for the pod                                                                                                                                    | `{}`            |
| `controlplane.autoscaling.vpa.updatePolicy.updateMode` | Autoscaling update policy                                                                                                                                                | `Auto`          |
| `controlplane.autoscaling.hpa.enabled`                 | Enable HPA for controlplane pods                                                                                                                                         | `false`         |
| `controlplane.autoscaling.hpa.minReplicas`             | Minimum number of replicas                                                                                                                                               | `""`            |
| `controlplane.autoscaling.hpa.maxReplicas`             | Maximum number of replicas                                                                                                                                               | `""`            |
| `controlplane.autoscaling.hpa.targetCPU`               | Target CPU utilization percentage                                                                                                                                        | `""`            |
| `controlplane.autoscaling.hpa.targetMemory`            | Target Memory utilization percentage                                                                                                                                     | `""`            |
| `controlplane.networkPolicy.enabled`                   | Specifies whether a NetworkPolicy should be created                                                                                                                      | `true`          |
| `controlplane.networkPolicy.allowExternal`             | Don't require client label for connections                                                                                                                               | `true`          |
| `controlplane.networkPolicy.allowExternalEgress`       | Allow the pod to access any range of port and all destinations.                                                                                                          | `true`          |
| `controlplane.networkPolicy.extraIngress`              | Add extra ingress rules to the NetworkPolicy                                                                                                                             | `[]`            |
| `controlplane.networkPolicy.extraEgress`               | Add extra ingress rules to the NetworkPolicy                                                                                                                             | `[]`            |
| `controlplane.networkPolicy.ingressNSMatchLabels`      | Labels to match to allow traffic from other namespaces                                                                                                                   | `{}`            |
| `controlplane.networkPolicy.ingressNSPodMatchLabels`   | Pod labels to match to allow traffic from other namespaces                                                                                                               | `{}`            |

### Artifact Content Addressable (CAS) API

| Name                         | Description                                                                                                                                                                                                                                           | Value             |
| ---------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------- |
| `cas.replicaCount`           | Number of replicas                                                                                                                                                                                                                                    | `2`               |
| `cas.defaultMaxEntrySize`    | Maximum size for each entry in the CAS backend, default 100MB                                                                                                                                                                                         |                   |
| `cas.externalURL`            | Optional External URL for the CAS service. If not set it will be derived from the ingress and service configuration                                                                                                                                   |                   |
| `cas.nats`                   | optional NATS configuration for audit events publishing. The stream is owned and configured by the control plane, the CAS only publishes to it.                                                                                                       |                   |
| `cas.nats.enabled`           | Enable audit events publishing through a Nats stream                                                                                                                                                                                                  | `false`           |
| `cas.nats.host`              | NATS Host                                                                                                                                                                                                                                             | `""`              |
| `cas.nats.port`              | NATS Port                                                                                                                                                                                                                                             | `4222`            |
| `cas.nats.token`             | NATS Client authentication token                                                                                                                                                                                                                      | `""`              |
| `cas.image.registry`         | Image registry                                                                                                                                                                                                                                        | `REGISTRY_NAME`   |
| `cas.image.repository`       | Image repository                                                                                                                                                                                                                                      | `REPOSITORY_NAME` |
| `cas.containerPorts.http`    | controlplane HTTP container port                                                                                                                                                                                                                      | `8000`            |
| `cas.containerPorts.grpc`    | controlplane gRPC container port                                                                                                                                                                                                                      | `9000`            |
| `cas.containerPorts.metrics` | controlplane prometheus metrics container port                                                                                                                                                                                                        | `5000`            |
| `cas.tls.existingSecret`     | Secret with tls.crt and tls.key for both listeners. Direct clients must use TLS. Public Ingress TLS termination remains separate. The legacy tlsConfig.secret.name value is also supported. | `""`              |

### CAS Networking

| Name                                      | Description                                                                                                                      | Value                    |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| `cas.service.type`                        | Service type                                                                                                                     | `ClusterIP`              |
| `cas.service.ports.http`                  | cas service HTTP port                                                                                                            | `80`                     |
| `cas.service.ports.https`                 | cas service HTTPS port                                                                                                           | `443`                    |
| `cas.service.nodePorts.http`              | Node port for HTTP                                                                                                               | `""`                     |
| `cas.service.nodePorts.https`             | Node port for HTTPS                                                                                                              | `""`                     |
| `cas.service.clusterIP`                   | cas service Cluster IP                                                                                                           | `""`                     |
| `cas.service.loadBalancerIP`              | cas service Load Balancer IP                                                                                                     | `""`                     |
| `cas.service.loadBalancerSourceRanges`    | cas service Load Balancer sources                                                                                                | `[]`                     |
| `cas.service.externalTrafficPolicy`       | cas service external traffic policy                                                                                              | `Cluster`                |
| `cas.service.annotations`                 | Annotations for the shared HTTP and gRPC service. Traefik uses h2c or HTTPS to match shared listener TLS.                        | See values.yaml          |
| `cas.service.extraPorts`                  | Extra ports to expose in cas service (normally used with the `sidecars` value)                                                   | `[]`                     |
| `cas.service.sessionAffinity`             | Control where client requests go, to the same pod or round-robin                                                                 | `None`                   |
| `cas.service.sessionAffinityConfig`       | Additional settings for the sessionAffinity                                                                                      | `{}`                     |
| `cas.serviceAPI.type`                     | Deprecated gRPC-only Service type. Use the shared `cas.service` and set `useLegacyGRPCEndpoints` to false                        | `ClusterIP`              |
| `cas.serviceAPI.ports.http`               | cas service HTTP port                                                                                                            | `80`                     |
| `cas.serviceAPI.ports.https`              | cas service HTTPS port                                                                                                           | `443`                    |
| `cas.serviceAPI.nodePorts.http`           | Node port for HTTP                                                                                                               | `""`                     |
| `cas.serviceAPI.nodePorts.https`          | Node port for HTTPS                                                                                                              | `""`                     |
| `cas.serviceAPI.clusterIP`                | cas service Cluster IP                                                                                                           | `""`                     |
| `cas.serviceAPI.loadBalancerIP`           | cas service Load Balancer IP                                                                                                     | `""`                     |
| `cas.serviceAPI.loadBalancerSourceRanges` | cas service Load Balancer sources                                                                                                | `[]`                     |
| `cas.serviceAPI.externalTrafficPolicy`    | cas service external traffic policy                                                                                              | `Cluster`                |
| `cas.serviceAPI.annotations`              | Additional custom annotations for cas service                                                                                    |                          |
| `cas.serviceAPI.extraPorts`               | Extra ports to expose in cas service (normally used with the `sidecars` value)                                                   | `[]`                     |
| `cas.serviceAPI.sessionAffinity`          | Control where client requests go, to the same pod or round-robin                                                                 | `None`                   |
| `cas.serviceAPI.sessionAffinityConfig`    | Additional settings for the sessionAffinity                                                                                      | `{}`                     |
| `cas.ingress.enabled`                     | Enable ingress record generation for controlplane                                                                                | `false`                  |
| `cas.ingress.pathType`                    | Ingress path type                                                                                                                | `ImplementationSpecific` |
| `cas.ingress.hostname`                    | Default host for the ingress record                                                                                              | `cas.dev.local`          |
| `cas.ingress.ingressClassName`            | IngressClass that will be be used to implement the Ingress (Kubernetes 1.18+)                                                    | `""`                     |
| `cas.ingress.path`                        | Default path for the ingress record                                                                                              | `/`                      |
| `cas.ingress.annotations`                 | Annotations for the shared CAS ingress: HTTP/2 (gRPC) upstream plus the upload body limits.                                      | See values.yaml          |
| `cas.ingress.tls`                         | Enable TLS configuration for the host defined at `controlplane.ingress.hostname` parameter                                       | `false`                  |
| `cas.ingress.selfSigned`                  | Create a TLS secret for this ingress record using self-signed certificates generated by Helm                                     | `false`                  |
| `cas.ingress.extraHosts`                  | An array with additional hostname(s) to be covered with the ingress record                                                       | `[]`                     |
| `cas.ingress.extraPaths`                  | An array with additional arbitrary paths that may need to be added to the ingress under the main host                            | `[]`                     |
| `cas.ingress.extraTls`                    | TLS configuration for additional hostname(s) to be covered with this ingress record                                              | `[]`                     |
| `cas.ingress.secrets`                     | Custom TLS certificates as secrets                                                                                               | `[]`                     |
| `cas.ingress.extraRules`                  | Additional rules to be covered with this ingress record                                                                          | `[]`                     |
| `cas.ingressAPI.enabled`                  | Enable the deprecated gRPC-only ingress for CAS. Use the shared `cas.ingress` and set `useLegacyGRPCEndpoints` to false          | `false`                  |
| `cas.ingressAPI.pathType`                 | Ingress path type                                                                                                                | `ImplementationSpecific` |
| `cas.ingressAPI.hostname`                 | Default host for the ingress record                                                                                              | `api.cas.dev.local`      |
| `cas.ingressAPI.ingressClassName`         | IngressClass that will be be used to implement the Ingress (Kubernetes 1.18+)                                                    | `""`                     |
| `cas.ingressAPI.path`                     | Default path for the ingress record                                                                                              | `/`                      |
| `cas.ingressAPI.annotations`              | Additional annotations for the Ingress resource. To enable certificate autogeneration, place here your cert-manager annotations. |                          |
| `cas.ingressAPI.tls`                      | Enable TLS configuration for the host defined at `controlplane.ingress.hostname` parameter                                       | `false`                  |
| `cas.ingressAPI.selfSigned`               | Create a TLS secret for this ingress record using self-signed certificates generated by Helm                                     | `false`                  |
| `cas.ingressAPI.extraHosts`               | An array with additional hostname(s) to be covered with the ingress record                                                       | `[]`                     |
| `cas.ingressAPI.extraPaths`               | An array with additional arbitrary paths that may need to be added to the ingress under the main host                            | `[]`                     |
| `cas.ingressAPI.extraTls`                 | TLS configuration for additional hostname(s) to be covered with this ingress record                                              | `[]`                     |
| `cas.ingressAPI.secrets`                  | Custom TLS certificates as secrets                                                                                               | `[]`                     |
| `cas.ingressAPI.extraRules`               | Additional rules to be covered with this ingress record                                                                          | `[]`                     |

### CAS Misc

| Name                     | Description                            | Value        |
| ------------------------ | -------------------------------------- | ------------ |
| `cas.sentry.enabled`     | Enable sentry.io alerting              | `false`      |
| `cas.sentry.dsn`         | DSN endpoint                           | `""`         |
| `cas.sentry.environment` | Environment tag                        | `production` |
| `cas.customCAs`          | List of custom CA certificates content | `[]`         |

### CAS Misc

| Name                                                    | Description                                                                                                                                                                                                                                         | Value            |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------- |
| `cas.resourcesPreset`                                   | Set init container resources according to one common preset (allowed values: none, nano, small, medium, large, xlarge, 2xlarge). This is ignored if volumePermissions.resources is set (volumePermissions.resources is recommended for production). | `micro`          |
| `cas.resources`                                         | Set cas container requests and limits for different resources like CPU or memory (essential for production workloads)                                                                                                                               | `{}`             |
| `cas.podSecurityContext.enabled`                        | Enable cas pods' Security Context                                                                                                                                                                                                                   | `true`           |
| `cas.podSecurityContext.fsGroupChangePolicy`            | Set filesystem group change policy for cas pods                                                                                                                                                                                                     | `Always`         |
| `cas.podSecurityContext.sysctls`                        | Set kernel settings using the sysctl interface for cas pods                                                                                                                                                                                         | `[]`             |
| `cas.podSecurityContext.supplementalGroups`             | Set filesystem extra groups for cas pods                                                                                                                                                                                                            | `[]`             |
| `cas.podSecurityContext.fsGroup`                        | Set fsGroup in cas pods' Security Context                                                                                                                                                                                                           | `1001`           |
| `cas.containerSecurityContext.enabled`                  | Enabled cas container' Security Context                                                                                                                                                                                                             | `true`           |
| `cas.containerSecurityContext.seLinuxOptions`           | Set SELinux options in cas container                                                                                                                                                                                                                | `{}`             |
| `cas.containerSecurityContext.runAsUser`                | Set runAsUser in cas container' Security Context                                                                                                                                                                                                    | `1001`           |
| `cas.containerSecurityContext.runAsGroup`               | Set runAsGroup in cas container' Security Context                                                                                                                                                                                                   | `1001`           |
| `cas.containerSecurityContext.runAsNonRoot`             | Set runAsNonRoot in cas container' Security Context                                                                                                                                                                                                 | `true`           |
| `cas.containerSecurityContext.readOnlyRootFilesystem`   | Set readOnlyRootFilesystem in cas container' Security Context                                                                                                                                                                                       | `true`           |
| `cas.containerSecurityContext.privileged`               | Set privileged in cas container' Security Context                                                                                                                                                                                                   | `false`          |
| `cas.containerSecurityContext.allowPrivilegeEscalation` | Set allowPrivilegeEscalation in cas container' Security Context                                                                                                                                                                                     | `false`          |
| `cas.containerSecurityContext.capabilities.drop`        | List of capabilities to be dropped in cas container                                                                                                                                                                                                 | `["ALL"]`        |
| `cas.containerSecurityContext.seccompProfile.type`      | Set seccomp profile in cas container                                                                                                                                                                                                                | `RuntimeDefault` |
| `cas.automountServiceAccountToken`                      | Mount Service Account token in cas pods                                                                                                                                                                                                             | `false`          |
| `cas.hostAliases`                                       | cas pods host aliases                                                                                                                                                                                                                               | `[]`             |
| `cas.deploymentAnnotations`                             | Annotations for cas deployment                                                                                                                                                                                                                      | `{}`             |
| `cas.podAnnotations`                                    | Annotations for cas pods                                                                                                                                                                                                                            | `{}`             |
| `cas.podLabels`                                         | Extra labels for cas pods                                                                                                                                                                                                                           | `{}`             |
| `cas.podAffinityPreset`                                 | Pod affinity preset. Ignored if `cas.affinity` is set. Allowed values: `soft` or `hard`                                                                                                                                                             | `""`             |
| `cas.podAntiAffinityPreset`                             | Pod anti-affinity preset. Ignored if `cas.affinity` is set. Allowed values: `soft` or `hard`                                                                                                                                                        | `soft`           |
| `cas.nodeAffinityPreset.type`                           | Node affinity preset type. Ignored if `cas.affinity` is set. Allowed values: `soft` or `hard`                                                                                                                                                       | `""`             |
| `cas.nodeAffinityPreset.key`                            | Node label key to match. Ignored if `cas.affinity` is set                                                                                                                                                                                           | `""`             |
| `cas.nodeAffinityPreset.values`                         | Node label values to match. Ignored if `cas.affinity` is set                                                                                                                                                                                        | `[]`             |
| `cas.affinity`                                          | Affinity for cas pods assignment                                                                                                                                                                                                                    | `{}`             |
| `cas.nodeSelector`                                      | Node labels for cas pods assignment                                                                                                                                                                                                                 | `{}`             |
| `cas.tolerations`                                       | Tolerations for cas pods assignment                                                                                                                                                                                                                 | `[]`             |
| `cas.updateStrategy.type`                               | cas deployment strategy type                                                                                                                                                                                                                        | `RollingUpdate`  |
| `cas.priorityClassName`                                 | cas pods' priorityClassName                                                                                                                                                                                                                         | `""`             |
| `cas.topologySpreadConstraints`                         | Topology Spread Constraints for cas pod assignment spread across your cluster among failure-domains                                                                                                                                                 | `[]`             |
| `cas.schedulerName`                                     | Name of the k8s scheduler (other than default) for cas pods                                                                                                                                                                                         | `""`             |
| `cas.terminationGracePeriodSeconds`                     | Seconds cas pods need to terminate gracefully                                                                                                                                                                                                       | `""`             |
| `cas.lifecycleHooks`                                    | for cas containers to automate configuration before or after startup                                                                                                                                                                                | `{}`             |
| `cas.extraEnvVars`                                      | Array with extra environment variables to add to cas containers                                                                                                                                                                                     | `[]`             |
| `cas.extraEnvVarsCM`                                    | Name of existing ConfigMap containing extra env vars for cas containers                                                                                                                                                                             | `""`             |
| `cas.extraEnvVarsSecret`                                | Name of existing Secret containing extra env vars for cas containers                                                                                                                                                                                | `""`             |
| `cas.extraVolumes`                                      | Optionally specify extra list of additional volumes for the cas pods                                                                                                                                                                                | `[]`             |
| `cas.extraVolumeMounts`                                 | Optionally specify extra list of additional volumeMounts for the cas containers                                                                                                                                                                     | `[]`             |
| `cas.sidecars`                                          | Add additional sidecar containers to the cas pods                                                                                                                                                                                                   | `[]`             |
| `cas.initContainers`                                    | Add additional init containers to the cas pods                                                                                                                                                                                                      | `[]`             |
| `cas.pdb.create`                                        | Enable/disable a Pod Disruption Budget creation                                                                                                                                                                                                     | `true`           |
| `cas.pdb.minAvailable`                                  | Minimum number/percentage of pods that should remain scheduled                                                                                                                                                                                      | `""`             |
| `cas.pdb.maxUnavailable`                                | Maximum number/percentage of pods that may be made unavailable. Defaults to `1` if both `cas.pdb.minAvailable` and `cas.pdb.maxUnavailable` are empty.                                                                                              | `""`             |
| `cas.autoscaling.vpa.enabled`                           | Enable VPA for cas pods                                                                                                                                                                                                                             | `false`          |
| `cas.autoscaling.vpa.annotations`                       | Annotations for VPA resource                                                                                                                                                                                                                        | `{}`             |
| `cas.autoscaling.vpa.controlledResources`               | VPA List of resources that the vertical pod autoscaler can control. Defaults to cpu and memory                                                                                                                                                      | `[]`             |
| `cas.autoscaling.vpa.maxAllowed`                        | VPA Max allowed resources for the pod                                                                                                                                                                                                               | `{}`             |
| `cas.autoscaling.vpa.minAllowed`                        | VPA Min allowed resources for the pod                                                                                                                                                                                                               | `{}`             |
| `cas.autoscaling.vpa.updatePolicy.updateMode`           | Autoscaling update policy                                                                                                                                                                                                                           | `Auto`           |
| `cas.autoscaling.hpa.enabled`                           | Enable HPA for cas pods                                                                                                                                                                                                                             | `false`          |
| `cas.autoscaling.hpa.minReplicas`                       | Minimum number of replicas                                                                                                                                                                                                                          | `""`             |
| `cas.autoscaling.hpa.maxReplicas`                       | Maximum number of replicas                                                                                                                                                                                                                          | `""`             |
| `cas.autoscaling.hpa.targetCPU`                         | Target CPU utilization percentage                                                                                                                                                                                                                   | `""`             |
| `cas.autoscaling.hpa.targetMemory`                      | Target Memory utilization percentage                                                                                                                                                                                                                | `nil`            |
| `cas.networkPolicy.enabled`                             | Specifies whether a NetworkPolicy should be created                                                                                                                                                                                                 | `true`           |
| `cas.networkPolicy.allowExternal`                       | Don't require client label for connections                                                                                                                                                                                                          | `true`           |
| `cas.networkPolicy.allowExternalEgress`                 | Allow the pod to access any range of port and all destinations.                                                                                                                                                                                     | `true`           |
| `cas.networkPolicy.extraIngress`                        | Add extra ingress rules to the NetworkPolicy                                                                                                                                                                                                        | `[]`             |
| `cas.networkPolicy.extraEgress`                         | Add extra ingress rules to the NetworkPolicy                                                                                                                                                                                                        | `[]`             |
| `cas.networkPolicy.ingressNSMatchLabels`                | Labels to match to allow traffic from other namespaces                                                                                                                                                                                              | `{}`             |
| `cas.networkPolicy.ingressNSPodMatchLabels`             | Pod labels to match to allow traffic from other namespaces                                                                                                                                                                                          | `{}`             |

### Dependencies

| Name                                 | Description                                                                                            | Value                                                                                    |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------- |
| `postgresql.enabled`                 | Switch to enable or disable the PostgreSQL helm chart                                                  | `true`                                                                                   |
| `postgresql.auth.enablePostgresUser` | Assign a password to the "postgres" admin user. Otherwise, remote access will be blocked for this user | `false`                                                                                  |
| `postgresql.auth.username`           | Name for a custom user to create                                                                       | `chainloop`                                                                              |
| `postgresql.auth.password`           | Password for the custom user to create                                                                 | `chainlooppwd`                                                                           |
| `postgresql.auth.database`           | Name for a custom database to create                                                                   | `chainloop-cp`                                                                           |
| `postgresql.auth.existingSecret`     | Name of existing secret to use for PostgreSQL credentials                                              | `""`                                                                                     |
| `vault.server.args`                  | Arguments to pass to the vault server. This is useful for setting the server in development mode       | `["server","-dev"]`                                                                      |
| `vault.server.config`                | Configuration for the vault server. Small override of default Bitnami configuration                    | `storage "inmem" {}
disable_mlock = true
ui = true
service_registration "kubernetes" {}` |
| `vault.server.extraEnvVars[0].name`  | Root token for the vault server                                                                        | `VAULT_DEV_ROOT_TOKEN_ID`                                                                |
| `vault.server.extraEnvVars[0].value` | The value of the root token. Default: notasecret                                                       | `notasecret`                                                                             |
| `vault.server.extraEnvVars[1].name`  | Address to listen on development mode                                                                  | `VAULT_DEV_LISTEN_ADDRESS`                                                               |
| `vault.server.extraEnvVars[1].value` | The address to listen on. Default: [::]:8200                                                           | `[::]:8200`                                                                              |

## License

Copyright &copy; 2023-2025 The Chainloop Authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

[https://www.apache.org/licenses/LICENSE-2.0](https://www.apache.org/licenses/LICENSE-2.0)

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
