/* eslint-disable */
import _m0 from "protobufjs/minimal";
import { Struct } from "../../google/protobuf/struct";
import { Timestamp } from "../../google/protobuf/timestamp";
import { BoolValue } from "../../google/protobuf/wrappers";
import {
  CraftingSchema,
  CraftingSchema_Material_MaterialType,
  craftingSchema_Material_MaterialTypeFromJSON,
  craftingSchema_Material_MaterialTypeToJSON,
  CraftingSchema_Runner_RunnerType,
  craftingSchema_Runner_RunnerTypeFromJSON,
  craftingSchema_Runner_RunnerTypeToJSON,
  CraftingSchemaV2,
} from "../../workflowcontract/v1/crafting_schema";

export const protobufPackage = "attestation.v1";

export interface Attestation {
  initializedAt?: Date;
  finishedAt?: Date;
  workflow?: WorkflowMetadata;
  materials: { [key: string]: Attestation_Material };
  /** Annotations for the attestation */
  annotations: { [key: string]: string };
  /** List of env variables */
  envVars: { [key: string]: string };
  runnerUrl: string;
  runnerType: CraftingSchema_Runner_RunnerType;
  /** Head Commit of the environment where the attestation was executed (optional) */
  head?: Commit;
  /** Policies that materials in this attestation were validated against */
  policyEvaluations: PolicyEvaluation[];
  /**
   * fail the attestation if policy evaluation fails. Set at init when the
   * organization or the workflow contract (policies.gate) enforces policies.
   */
  blockOnPolicyViolation: boolean;
  /** bypass policy check */
  bypassPolicyCheck: boolean;
  /** Signing options */
  signingOptions?: Attestation_SigningOptions;
  /** Runner environment in which the attestation was crafted */
  runnerEnvironment?: RunnerEnvironment;
  /** Authentication information used during attestation */
  auth?: Attestation_Auth;
  /** array of hostnames that are allowed to be used in the policies */
  policiesAllowedHostnames: string[];
  /** CAS backend information used during attestation */
  casBackend?: Attestation_CASBackend;
  /**
   * skip storing the environment variables automatically discovered by the CI runner.
   * The contract's env_allow_list is not affected by this flag.
   */
  skipRunnerEnvVars: boolean;
  /**
   * exact names of the environment variables whose values are replaced with "[REDACTED]",
   * as resolved by the control plane from the organization setting.
   * It applies to the runner env vars and to the contract's env_allow_list.
   */
  redactedEnvVars: string[];
  /**
   * replace the head commit author and the PR/MR author and reviewer logins with "[REDACTED]",
   * as set by the organization PII redaction setting
   */
  piiRedaction: boolean;
}

export interface Attestation_MaterialsEntry {
  key: string;
  value?: Attestation_Material;
}

export interface Attestation_AnnotationsEntry {
  key: string;
  value: string;
}

export interface Attestation_Material {
  id: string;
  string?: Attestation_Material_KeyVal | undefined;
  containerImage?: Attestation_Material_ContainerImage | undefined;
  artifact?: Attestation_Material_Artifact | undefined;
  sbomArtifact?: Attestation_Material_SBOMArtifact | undefined;
  addedAt?: Date;
  materialType: CraftingSchema_Material_MaterialType;
  /** Whether the material has been uploaded to the CAS */
  uploadedToCas: boolean;
  /**
   * If the material content has been injected inline in the attestation
   * leveraging a form of inline CAS
   */
  inlineCas: boolean;
  /** Annotations for the material */
  annotations: { [key: string]: string };
  output: boolean;
  required: boolean;
}

export interface Attestation_Material_AnnotationsEntry {
  key: string;
  value: string;
}

export interface Attestation_Material_KeyVal {
  /**
   * NOT USED, kept for compatibility with servers that still perform server-side validation``
   * TODO: remove after some time
   *
   * @deprecated
   */
  id: string;
  value: string;
  digest: string;
}

export interface Attestation_Material_ContainerImage {
  /**
   * NOT USED, kept for compatibility with servers that still perform server-side validation``
   * TODO: remove after some time
   *
   * @deprecated
   */
  id: string;
  name: string;
  digest: string;
  isSubject: boolean;
  /** provided tag */
  tag: string;
  /** Digest of the found signature for the image */
  signatureDigest: string;
  /** The provider in charge of the signature */
  signatureProvider: string;
  /** Base64 encoded signature payload, aka the OCI Signature Manifest */
  signature: string;
  /**
   * Indicates if the image has the latest tag. The image being checked
   * might not explicitly have the latest tag, but it could also be tagged
   * with the latest tag.
   */
  hasLatestTag?: boolean;
}

export interface Attestation_Material_Artifact {
  /**
   * NOT USED, kept for compatibility with servers that still perform server-side validation``
   * TODO: remove after some time
   *
   * @deprecated
   */
  id: string;
  /** filename, use for record purposes */
  name: string;
  /**
   * the digest is enough to retrieve the artifact since it's stored in a CAS
   * which also has annotated the fileName
   */
  digest: string;
  isSubject: boolean;
  /**
   * Inline content of the artifact.
   * This is optional and is used for small artifacts that can be stored inline in the attestation
   */
  content: Uint8Array;
}

export interface Attestation_Material_SBOMArtifact {
  /** The actual SBOM artifact */
  artifact?: Attestation_Material_Artifact;
  /** The Main component if any the SBOM is related to */
  mainComponent?: Attestation_Material_SBOMArtifact_MainComponent;
}

/** The main component of the SBOM */
export interface Attestation_Material_SBOMArtifact_MainComponent {
  /** The name of the main component */
  name: string;
  /** The version of the main component */
  version: string;
  /** The kind of the main component */
  kind: string;
}

export interface Attestation_EnvVarsEntry {
  key: string;
  value: string;
}

export interface Attestation_Auth {
  type: Attestation_Auth_AuthType;
  /** Identifier of the authentication (user ID, token ID, etc.) */
  id: string;
  /** Name of the API token. Set only for AUTH_TYPE_API_TOKEN. */
  name: string;
  /** OIDC subject ("sub" claim) of the federated token. Set only for AUTH_TYPE_FEDERATED. */
  subject: string;
}

export enum Attestation_Auth_AuthType {
  AUTH_TYPE_UNSPECIFIED = 0,
  AUTH_TYPE_USER = 1,
  AUTH_TYPE_API_TOKEN = 2,
  AUTH_TYPE_FEDERATED = 3,
  UNRECOGNIZED = -1,
}

export function attestation_Auth_AuthTypeFromJSON(object: any): Attestation_Auth_AuthType {
  switch (object) {
    case 0:
    case "AUTH_TYPE_UNSPECIFIED":
      return Attestation_Auth_AuthType.AUTH_TYPE_UNSPECIFIED;
    case 1:
    case "AUTH_TYPE_USER":
      return Attestation_Auth_AuthType.AUTH_TYPE_USER;
    case 2:
    case "AUTH_TYPE_API_TOKEN":
      return Attestation_Auth_AuthType.AUTH_TYPE_API_TOKEN;
    case 3:
    case "AUTH_TYPE_FEDERATED":
      return Attestation_Auth_AuthType.AUTH_TYPE_FEDERATED;
    case -1:
    case "UNRECOGNIZED":
    default:
      return Attestation_Auth_AuthType.UNRECOGNIZED;
  }
}

export function attestation_Auth_AuthTypeToJSON(object: Attestation_Auth_AuthType): string {
  switch (object) {
    case Attestation_Auth_AuthType.AUTH_TYPE_UNSPECIFIED:
      return "AUTH_TYPE_UNSPECIFIED";
    case Attestation_Auth_AuthType.AUTH_TYPE_USER:
      return "AUTH_TYPE_USER";
    case Attestation_Auth_AuthType.AUTH_TYPE_API_TOKEN:
      return "AUTH_TYPE_API_TOKEN";
    case Attestation_Auth_AuthType.AUTH_TYPE_FEDERATED:
      return "AUTH_TYPE_FEDERATED";
    case Attestation_Auth_AuthType.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export interface Attestation_CASBackend {
  /** UUID of the CAS backend */
  casBackendId: string;
  /** Name of the CAS backend */
  casBackendName: string;
  /** Whether this is a fallback backend */
  fallback: boolean;
}

export interface Attestation_SigningOptions {
  /** TSA URL */
  timestampAuthorityUrl: string;
  /** Signing CA to be used for signing */
  signingCa: string;
}

/** The runner environment in which the attestation was crafted */
export interface RunnerEnvironment {
  /** Workflow file path that was used during build */
  workflowFilePath: string;
  /** Runner environment name, i.e. github-hosted */
  environment: string;
  /** Whether the runner is authenticated, i.e. via the OIDC token */
  authenticated: boolean;
  /** Runner type */
  type: CraftingSchema_Runner_RunnerType;
  /** Runner URL */
  url: string;
}

/** A policy executed against an attestation or material */
export interface PolicyEvaluation {
  /** The policy name from the policy spec */
  name: string;
  materialName: string;
  /**
   * the body of the policy. This field will be empty if there is a FQDN reference to the policy
   *
   * @deprecated
   */
  body: string;
  /** Base64 representation of run scripts. It might be empty if there is a FQDN reference to the policy */
  sources: string[];
  /**
   * fully qualified reference to the policy
   * i.e
   * http://my-domain.com/foo.yaml
   * file://foo.yaml
   * chainloop://my-provider.com/foo@sha256:1234
   * NOTE: embedded policies will not have a reference
   * Deprecated: use policy_reference instead
   *
   * @deprecated
   */
  referenceDigest: string;
  /** @deprecated */
  referenceName: string;
  description: string;
  annotations: { [key: string]: string };
  /** The policy violations, if any */
  violations: PolicyEvaluation_Violation[];
  /** arguments, as they come from the policy attachment */
  with: { [key: string]: string };
  /** material type, if any, of the evaluated policy */
  type: CraftingSchema_Material_MaterialType;
  /** whether this evaluation was skipped or not (because of an invalid input, for example) */
  skipped: boolean;
  /** Evaluation messages, intended to communicate evaluation errors (invalid input) */
  skipReasons: string[];
  /** Group this evaluated policy belongs to, if any */
  policyReference?: PolicyEvaluation_Reference;
  groupReference?: PolicyEvaluation_Reference;
  /** List of requirements this policy contributes to satisfy */
  requirements: string[];
  /** Raw inputs and outputs from the policy engine, preserved for debugging. */
  rawResults: PolicyEvaluation_RawResult[];
  /** Whether the policy evaluation result should block the attestation (inherited from the policy attachment) */
  gate: boolean;
  /**
   * Names of policy inputs whose values were supplied or overridden at runtime
   * (e.g. via --policy-input-from-file) rather than coming solely from the
   * contract. The effective merged values live in `with`; this only records
   * which input names were touched at runtime. Empty means no runtime override.
   */
  runtimeInputOverrides: string[];
}

export interface PolicyEvaluation_AnnotationsEntry {
  key: string;
  value: string;
}

export interface PolicyEvaluation_WithEntry {
  key: string;
  value: string;
}

export interface PolicyEvaluation_Violation {
  subject: string;
  message: string;
  vulnerability?: PolicyVulnerabilityFinding | undefined;
  sast?: PolicySASTFinding | undefined;
  licenseViolation?:
    | PolicyLicenseViolationFinding
    | undefined;
  /**
   * Suppression hint set by the policy. When true the gate count
   * excludes this entry, but it is still stored in CAS and ingested
   * (audit trail preserved). Set by the policy author (typically based
   * on `assessment.effective_status`) — the engine reads the bool
   * without interpreting why.
   */
  suppress: boolean;
}

export interface PolicyEvaluation_Reference {
  name: string;
  digest: string;
  uri: string;
  orgName: string;
}

export interface PolicyEvaluation_RawResult {
  /** Input data provided to the policy engine */
  input: Uint8Array;
  /** Output data returned by the policy engine */
  output: Uint8Array;
}

/** Bundle of all policy evaluations for an attestation, stored as a CAS object. */
export interface PolicyEvaluationBundle {
  evaluations: PolicyEvaluation[];
}

/**
 * Output schema for vulnerability findings from policy evaluation.
 * Used when a policy declares finding_type: VULNERABILITY.
 */
export interface PolicyVulnerabilityFinding {
  /** Human-readable violation description */
  message: string;
  /** Vulnerability identifier (e.g., CVE-2024-1234, GHSA-xxxx) */
  externalId: string;
  /** Package URL of the affected component (e.g., pkg:golang/example.com/lib@v1.0.0) */
  packagePurl: string;
  /** Severity level (CRITICAL, HIGH, MEDIUM, LOW) */
  severity: string;
  /** CVSS v3 score (0.0-10.0) */
  cvssV3Score: number;
  /** CWE references (e.g., CWE-79, CWE-89) */
  cwes: string[];
  /** Suggested fix or upgrade path */
  recommendation: string;
  /** Optional longer description of the vulnerability */
  description: string;
  /** Version that fixes the vulnerability (e.g., "2.0.1", "1.3.4-patch1") */
  fixedVersion: string;
  /** Optional assessment context. See PolicyAssessmentResult. */
  assessment?:
    | PolicyAssessmentResult
    | undefined;
  /**
   * Optional location of the affected component copy — a file path
   * (e.g., "/opt/app/lib/ext/lib-1.2.3.jar") or, when no path is available,
   * the SBOM component reference. Distinguishes multiple copies of the same
   * package within a single artifact.
   */
  location: string;
}

/**
 * Output schema for SAST findings from policy evaluation.
 * Used when a policy declares finding_type: SAST.
 */
export interface PolicySASTFinding {
  /** Human-readable violation description */
  message: string;
  /** Tool-specific rule identifier (e.g., java:S1234, go-sec:G101) */
  ruleId: string;
  /** Severity level (CRITICAL, HIGH, MEDIUM, LOW) */
  severity: string;
  /** File path where the issue was found */
  location: string;
  /** Line number in the file */
  lineNumber: number;
  /** Code snippet showing the issue */
  codeSnippet: string;
  /** Suggested fix */
  recommendation: string;
  /** Optional numeric severity score from the scanner (scale is tool-defined) */
  severityScore?:
    | number
    | undefined;
  /** Optional assessment context. See PolicyAssessmentResult. */
  assessment?: PolicyAssessmentResult | undefined;
}

/**
 * Output schema for license violation findings from policy evaluation.
 * Used when a policy declares finding_type: LICENSE_VIOLATION.
 */
export interface PolicyLicenseViolationFinding {
  /** Human-readable violation description */
  message: string;
  /** Component name (e.g., "lodash") */
  componentName: string;
  /** Package URL (e.g., pkg:npm/lodash@4.17.21) */
  packagePurl: string;
  /** License identifier (e.g., "GPL-3.0", "AGPL-3.0") */
  licenseId: string;
  /** Human-readable license name */
  licenseName: string;
  /** Component version */
  componentVersion: string;
  /** Suggested fix */
  recommendation: string;
  /** Optional assessment context. See PolicyAssessmentResult. */
  assessment?: PolicyAssessmentResult | undefined;
}

/**
 * Assessment context attached to a policy finding by the policy engine via
 * the chainloop.effective_assessments builtin. Sent to CAS as part of the
 * PolicyEvaluationBundle.
 */
export interface PolicyAssessmentResult {
  /**
   * Precedence-resolved status across `assessments`. Values use the
   * platform's AssessmentStatus enum names, e.g.
   * "ASSESSMENT_STATUS_NOT_AFFECTED".
   */
  effectiveStatus: string;
  /** Assessments matching the finding's identity tuple. */
  assessments: PolicyAssessment[];
}

/**
 * Audit-critical subset of an assessment. Full record is reachable via
 * AssessmentService.Get on the platform using `id`.
 */
export interface PolicyAssessment {
  /** Platform assessment UUID. */
  id: string;
  /** Platform AssessmentStatus enum name, e.g. "ASSESSMENT_STATUS_NOT_AFFECTED". */
  status: string;
  /** Platform AssessmentScope enum name, e.g. "ASSESSMENT_SCOPE_PROJECT". */
  scope: string;
}

export interface Commit {
  hash: string;
  /** Commit authors might not include email i.e "Flux <>" */
  authorEmail: string;
  authorName: string;
  message: string;
  date?: Date;
  remotes: Commit_Remote[];
  signature: string;
  /** Platform verification information (GitHub/GitLab signature verification) */
  platformVerification?: Commit_CommitVerification | undefined;
}

export interface Commit_Remote {
  name: string;
  url: string;
}

export interface Commit_CommitVerification {
  /** Whether verification was attempted */
  attempted: boolean;
  /** Verification status */
  status: Commit_CommitVerification_VerificationStatus;
  /** Human-readable reason for the status */
  reason: string;
  /** Platform that performed the verification (e.g., "github", "gitlab") */
  platform: string;
  /** Optional: The signing key ID if verified */
  keyId: string;
  /** Optional: The signature algorithm used */
  signatureAlgorithm: string;
}

/**
 * buf:lint:ignore ENUM_VALUE_UPPER_SNAKE_CASE
 * buf:lint:ignore ENUM_VALUE_PREFIX
 * buf:lint:ignore ENUM_ZERO_VALUE_SUFFIX
 */
export enum Commit_CommitVerification_VerificationStatus {
  unspecified = 0,
  /** verified - Successfully verified by platform */
  verified = 1,
  /** unverified - Platform checked but signature is invalid/unverified */
  unverified = 2,
  /** unavailable - Verification could not be performed (no API access, network error, etc.) */
  unavailable = 3,
  /** not_applicable - Platform doesn't support verification or no commit signature present */
  not_applicable = 4,
  UNRECOGNIZED = -1,
}

export function commit_CommitVerification_VerificationStatusFromJSON(
  object: any,
): Commit_CommitVerification_VerificationStatus {
  switch (object) {
    case 0:
    case "unspecified":
      return Commit_CommitVerification_VerificationStatus.unspecified;
    case 1:
    case "verified":
      return Commit_CommitVerification_VerificationStatus.verified;
    case 2:
    case "unverified":
      return Commit_CommitVerification_VerificationStatus.unverified;
    case 3:
    case "unavailable":
      return Commit_CommitVerification_VerificationStatus.unavailable;
    case 4:
    case "not_applicable":
      return Commit_CommitVerification_VerificationStatus.not_applicable;
    case -1:
    case "UNRECOGNIZED":
    default:
      return Commit_CommitVerification_VerificationStatus.UNRECOGNIZED;
  }
}

export function commit_CommitVerification_VerificationStatusToJSON(
  object: Commit_CommitVerification_VerificationStatus,
): string {
  switch (object) {
    case Commit_CommitVerification_VerificationStatus.unspecified:
      return "unspecified";
    case Commit_CommitVerification_VerificationStatus.verified:
      return "verified";
    case Commit_CommitVerification_VerificationStatus.unverified:
      return "unverified";
    case Commit_CommitVerification_VerificationStatus.unavailable:
      return "unavailable";
    case Commit_CommitVerification_VerificationStatus.not_applicable:
      return "not_applicable";
    case Commit_CommitVerification_VerificationStatus.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

/** Intermediate information that will get stored in the system while the run is being executed */
export interface CraftingState {
  inputSchema?: CraftingSchema | undefined;
  schemaV2?: CraftingSchemaV2 | undefined;
  attestation?: Attestation;
  dryRun: boolean;
  /** External URL of the platform UI, if available */
  uiDashboardUrl: string;
}

export interface WorkflowMetadata {
  name: string;
  project: string;
  /**
   * kept for backwards compatibility with remote state storage
   *
   * @deprecated
   */
  projectVersion: string;
  /** project version */
  version?: ProjectVersion;
  team: string;
  workflowId: string;
  /** Not required since we might be doing a dry-run */
  workflowRunId: string;
  schemaRevision: string;
  /** contract name (contract version is "schema_revision") */
  contractName: string;
  /** organization name */
  organization: string;
}

export interface ProjectVersion {
  version: string;
  /** if it's pre-release */
  prerelease: boolean;
  markAsReleased: boolean;
}

/**
 * Proto representation of the in-toto v1 ResourceDescriptor.
 * https://github.com/in-toto/attestation/blob/main/spec/v1/resource_descriptor.md
 * Validation of all fields is left to the users of this proto.
 */
export interface ResourceDescriptor {
  name: string;
  uri: string;
  digest: { [key: string]: string };
  content: Uint8Array;
  downloadLocation: string;
  mediaType: string;
  /**
   * Per the Struct protobuf spec, this type corresponds to
   * a JSON Object, which is truly a map<string, Value> under the hood.
   * So, the Struct a) is still consistent with our specification for
   * the `annotations` field, and b) has native support in some language
   * bindings making their use easier in implementations.
   * See: https://pkg.go.dev/google.golang.org/protobuf/types/known/structpb#Struct
   */
  annotations?: { [key: string]: any };
}

export interface ResourceDescriptor_DigestEntry {
  key: string;
  value: string;
}

function createBaseAttestation(): Attestation {
  return {
    initializedAt: undefined,
    finishedAt: undefined,
    workflow: undefined,
    materials: {},
    annotations: {},
    envVars: {},
    runnerUrl: "",
    runnerType: 0,
    head: undefined,
    policyEvaluations: [],
    blockOnPolicyViolation: false,
    bypassPolicyCheck: false,
    signingOptions: undefined,
    runnerEnvironment: undefined,
    auth: undefined,
    policiesAllowedHostnames: [],
    casBackend: undefined,
    skipRunnerEnvVars: false,
    redactedEnvVars: [],
    piiRedaction: false,
  };
}

export const Attestation = {
  encode(message: Attestation, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.initializedAt !== undefined) {
      Timestamp.encode(toTimestamp(message.initializedAt), writer.uint32(10).fork()).ldelim();
    }
    if (message.finishedAt !== undefined) {
      Timestamp.encode(toTimestamp(message.finishedAt), writer.uint32(18).fork()).ldelim();
    }
    if (message.workflow !== undefined) {
      WorkflowMetadata.encode(message.workflow, writer.uint32(26).fork()).ldelim();
    }
    Object.entries(message.materials).forEach(([key, value]) => {
      Attestation_MaterialsEntry.encode({ key: key as any, value }, writer.uint32(34).fork()).ldelim();
    });
    Object.entries(message.annotations).forEach(([key, value]) => {
      Attestation_AnnotationsEntry.encode({ key: key as any, value }, writer.uint32(42).fork()).ldelim();
    });
    Object.entries(message.envVars).forEach(([key, value]) => {
      Attestation_EnvVarsEntry.encode({ key: key as any, value }, writer.uint32(50).fork()).ldelim();
    });
    if (message.runnerUrl !== "") {
      writer.uint32(58).string(message.runnerUrl);
    }
    if (message.runnerType !== 0) {
      writer.uint32(64).int32(message.runnerType);
    }
    if (message.head !== undefined) {
      Commit.encode(message.head, writer.uint32(74).fork()).ldelim();
    }
    for (const v of message.policyEvaluations) {
      PolicyEvaluation.encode(v!, writer.uint32(82).fork()).ldelim();
    }
    if (message.blockOnPolicyViolation === true) {
      writer.uint32(104).bool(message.blockOnPolicyViolation);
    }
    if (message.bypassPolicyCheck === true) {
      writer.uint32(112).bool(message.bypassPolicyCheck);
    }
    if (message.signingOptions !== undefined) {
      Attestation_SigningOptions.encode(message.signingOptions, writer.uint32(122).fork()).ldelim();
    }
    if (message.runnerEnvironment !== undefined) {
      RunnerEnvironment.encode(message.runnerEnvironment, writer.uint32(130).fork()).ldelim();
    }
    if (message.auth !== undefined) {
      Attestation_Auth.encode(message.auth, writer.uint32(138).fork()).ldelim();
    }
    for (const v of message.policiesAllowedHostnames) {
      writer.uint32(146).string(v!);
    }
    if (message.casBackend !== undefined) {
      Attestation_CASBackend.encode(message.casBackend, writer.uint32(154).fork()).ldelim();
    }
    if (message.skipRunnerEnvVars === true) {
      writer.uint32(160).bool(message.skipRunnerEnvVars);
    }
    for (const v of message.redactedEnvVars) {
      writer.uint32(170).string(v!);
    }
    if (message.piiRedaction === true) {
      writer.uint32(176).bool(message.piiRedaction);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.initializedAt = fromTimestamp(Timestamp.decode(reader, reader.uint32()));
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.finishedAt = fromTimestamp(Timestamp.decode(reader, reader.uint32()));
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.workflow = WorkflowMetadata.decode(reader, reader.uint32());
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          const entry4 = Attestation_MaterialsEntry.decode(reader, reader.uint32());
          if (entry4.value !== undefined) {
            message.materials[entry4.key] = entry4.value;
          }
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          const entry5 = Attestation_AnnotationsEntry.decode(reader, reader.uint32());
          if (entry5.value !== undefined) {
            message.annotations[entry5.key] = entry5.value;
          }
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          const entry6 = Attestation_EnvVarsEntry.decode(reader, reader.uint32());
          if (entry6.value !== undefined) {
            message.envVars[entry6.key] = entry6.value;
          }
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.runnerUrl = reader.string();
          continue;
        case 8:
          if (tag !== 64) {
            break;
          }

          message.runnerType = reader.int32() as any;
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          message.head = Commit.decode(reader, reader.uint32());
          continue;
        case 10:
          if (tag !== 82) {
            break;
          }

          message.policyEvaluations.push(PolicyEvaluation.decode(reader, reader.uint32()));
          continue;
        case 13:
          if (tag !== 104) {
            break;
          }

          message.blockOnPolicyViolation = reader.bool();
          continue;
        case 14:
          if (tag !== 112) {
            break;
          }

          message.bypassPolicyCheck = reader.bool();
          continue;
        case 15:
          if (tag !== 122) {
            break;
          }

          message.signingOptions = Attestation_SigningOptions.decode(reader, reader.uint32());
          continue;
        case 16:
          if (tag !== 130) {
            break;
          }

          message.runnerEnvironment = RunnerEnvironment.decode(reader, reader.uint32());
          continue;
        case 17:
          if (tag !== 138) {
            break;
          }

          message.auth = Attestation_Auth.decode(reader, reader.uint32());
          continue;
        case 18:
          if (tag !== 146) {
            break;
          }

          message.policiesAllowedHostnames.push(reader.string());
          continue;
        case 19:
          if (tag !== 154) {
            break;
          }

          message.casBackend = Attestation_CASBackend.decode(reader, reader.uint32());
          continue;
        case 20:
          if (tag !== 160) {
            break;
          }

          message.skipRunnerEnvVars = reader.bool();
          continue;
        case 21:
          if (tag !== 170) {
            break;
          }

          message.redactedEnvVars.push(reader.string());
          continue;
        case 22:
          if (tag !== 176) {
            break;
          }

          message.piiRedaction = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation {
    return {
      initializedAt: isSet(object.initializedAt) ? fromJsonTimestamp(object.initializedAt) : undefined,
      finishedAt: isSet(object.finishedAt) ? fromJsonTimestamp(object.finishedAt) : undefined,
      workflow: isSet(object.workflow) ? WorkflowMetadata.fromJSON(object.workflow) : undefined,
      materials: isObject(object.materials)
        ? Object.entries(object.materials).reduce<{ [key: string]: Attestation_Material }>((acc, [key, value]) => {
          acc[key] = Attestation_Material.fromJSON(value);
          return acc;
        }, {})
        : {},
      annotations: isObject(object.annotations)
        ? Object.entries(object.annotations).reduce<{ [key: string]: string }>((acc, [key, value]) => {
          acc[key] = String(value);
          return acc;
        }, {})
        : {},
      envVars: isObject(object.envVars)
        ? Object.entries(object.envVars).reduce<{ [key: string]: string }>((acc, [key, value]) => {
          acc[key] = String(value);
          return acc;
        }, {})
        : {},
      runnerUrl: isSet(object.runnerUrl) ? String(object.runnerUrl) : "",
      runnerType: isSet(object.runnerType) ? craftingSchema_Runner_RunnerTypeFromJSON(object.runnerType) : 0,
      head: isSet(object.head) ? Commit.fromJSON(object.head) : undefined,
      policyEvaluations: Array.isArray(object?.policyEvaluations)
        ? object.policyEvaluations.map((e: any) => PolicyEvaluation.fromJSON(e))
        : [],
      blockOnPolicyViolation: isSet(object.blockOnPolicyViolation) ? Boolean(object.blockOnPolicyViolation) : false,
      bypassPolicyCheck: isSet(object.bypassPolicyCheck) ? Boolean(object.bypassPolicyCheck) : false,
      signingOptions: isSet(object.signingOptions)
        ? Attestation_SigningOptions.fromJSON(object.signingOptions)
        : undefined,
      runnerEnvironment: isSet(object.runnerEnvironment)
        ? RunnerEnvironment.fromJSON(object.runnerEnvironment)
        : undefined,
      auth: isSet(object.auth) ? Attestation_Auth.fromJSON(object.auth) : undefined,
      policiesAllowedHostnames: Array.isArray(object?.policiesAllowedHostnames)
        ? object.policiesAllowedHostnames.map((e: any) => String(e))
        : [],
      casBackend: isSet(object.casBackend) ? Attestation_CASBackend.fromJSON(object.casBackend) : undefined,
      skipRunnerEnvVars: isSet(object.skipRunnerEnvVars) ? Boolean(object.skipRunnerEnvVars) : false,
      redactedEnvVars: Array.isArray(object?.redactedEnvVars) ? object.redactedEnvVars.map((e: any) => String(e)) : [],
      piiRedaction: isSet(object.piiRedaction) ? Boolean(object.piiRedaction) : false,
    };
  },

  toJSON(message: Attestation): unknown {
    const obj: any = {};
    message.initializedAt !== undefined && (obj.initializedAt = message.initializedAt.toISOString());
    message.finishedAt !== undefined && (obj.finishedAt = message.finishedAt.toISOString());
    message.workflow !== undefined &&
      (obj.workflow = message.workflow ? WorkflowMetadata.toJSON(message.workflow) : undefined);
    obj.materials = {};
    if (message.materials) {
      Object.entries(message.materials).forEach(([k, v]) => {
        obj.materials[k] = Attestation_Material.toJSON(v);
      });
    }
    obj.annotations = {};
    if (message.annotations) {
      Object.entries(message.annotations).forEach(([k, v]) => {
        obj.annotations[k] = v;
      });
    }
    obj.envVars = {};
    if (message.envVars) {
      Object.entries(message.envVars).forEach(([k, v]) => {
        obj.envVars[k] = v;
      });
    }
    message.runnerUrl !== undefined && (obj.runnerUrl = message.runnerUrl);
    message.runnerType !== undefined && (obj.runnerType = craftingSchema_Runner_RunnerTypeToJSON(message.runnerType));
    message.head !== undefined && (obj.head = message.head ? Commit.toJSON(message.head) : undefined);
    if (message.policyEvaluations) {
      obj.policyEvaluations = message.policyEvaluations.map((e) => e ? PolicyEvaluation.toJSON(e) : undefined);
    } else {
      obj.policyEvaluations = [];
    }
    message.blockOnPolicyViolation !== undefined && (obj.blockOnPolicyViolation = message.blockOnPolicyViolation);
    message.bypassPolicyCheck !== undefined && (obj.bypassPolicyCheck = message.bypassPolicyCheck);
    message.signingOptions !== undefined && (obj.signingOptions = message.signingOptions
      ? Attestation_SigningOptions.toJSON(message.signingOptions)
      : undefined);
    message.runnerEnvironment !== undefined && (obj.runnerEnvironment = message.runnerEnvironment
      ? RunnerEnvironment.toJSON(message.runnerEnvironment)
      : undefined);
    message.auth !== undefined && (obj.auth = message.auth ? Attestation_Auth.toJSON(message.auth) : undefined);
    if (message.policiesAllowedHostnames) {
      obj.policiesAllowedHostnames = message.policiesAllowedHostnames.map((e) => e);
    } else {
      obj.policiesAllowedHostnames = [];
    }
    message.casBackend !== undefined &&
      (obj.casBackend = message.casBackend ? Attestation_CASBackend.toJSON(message.casBackend) : undefined);
    message.skipRunnerEnvVars !== undefined && (obj.skipRunnerEnvVars = message.skipRunnerEnvVars);
    if (message.redactedEnvVars) {
      obj.redactedEnvVars = message.redactedEnvVars.map((e) => e);
    } else {
      obj.redactedEnvVars = [];
    }
    message.piiRedaction !== undefined && (obj.piiRedaction = message.piiRedaction);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation>, I>>(base?: I): Attestation {
    return Attestation.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation>, I>>(object: I): Attestation {
    const message = createBaseAttestation();
    message.initializedAt = object.initializedAt ?? undefined;
    message.finishedAt = object.finishedAt ?? undefined;
    message.workflow = (object.workflow !== undefined && object.workflow !== null)
      ? WorkflowMetadata.fromPartial(object.workflow)
      : undefined;
    message.materials = Object.entries(object.materials ?? {}).reduce<{ [key: string]: Attestation_Material }>(
      (acc, [key, value]) => {
        if (value !== undefined) {
          acc[key] = Attestation_Material.fromPartial(value);
        }
        return acc;
      },
      {},
    );
    message.annotations = Object.entries(object.annotations ?? {}).reduce<{ [key: string]: string }>(
      (acc, [key, value]) => {
        if (value !== undefined) {
          acc[key] = String(value);
        }
        return acc;
      },
      {},
    );
    message.envVars = Object.entries(object.envVars ?? {}).reduce<{ [key: string]: string }>((acc, [key, value]) => {
      if (value !== undefined) {
        acc[key] = String(value);
      }
      return acc;
    }, {});
    message.runnerUrl = object.runnerUrl ?? "";
    message.runnerType = object.runnerType ?? 0;
    message.head = (object.head !== undefined && object.head !== null) ? Commit.fromPartial(object.head) : undefined;
    message.policyEvaluations = object.policyEvaluations?.map((e) => PolicyEvaluation.fromPartial(e)) || [];
    message.blockOnPolicyViolation = object.blockOnPolicyViolation ?? false;
    message.bypassPolicyCheck = object.bypassPolicyCheck ?? false;
    message.signingOptions = (object.signingOptions !== undefined && object.signingOptions !== null)
      ? Attestation_SigningOptions.fromPartial(object.signingOptions)
      : undefined;
    message.runnerEnvironment = (object.runnerEnvironment !== undefined && object.runnerEnvironment !== null)
      ? RunnerEnvironment.fromPartial(object.runnerEnvironment)
      : undefined;
    message.auth = (object.auth !== undefined && object.auth !== null)
      ? Attestation_Auth.fromPartial(object.auth)
      : undefined;
    message.policiesAllowedHostnames = object.policiesAllowedHostnames?.map((e) => e) || [];
    message.casBackend = (object.casBackend !== undefined && object.casBackend !== null)
      ? Attestation_CASBackend.fromPartial(object.casBackend)
      : undefined;
    message.skipRunnerEnvVars = object.skipRunnerEnvVars ?? false;
    message.redactedEnvVars = object.redactedEnvVars?.map((e) => e) || [];
    message.piiRedaction = object.piiRedaction ?? false;
    return message;
  },
};

function createBaseAttestation_MaterialsEntry(): Attestation_MaterialsEntry {
  return { key: "", value: undefined };
}

export const Attestation_MaterialsEntry = {
  encode(message: Attestation_MaterialsEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== undefined) {
      Attestation_Material.encode(message.value, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_MaterialsEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_MaterialsEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = Attestation_Material.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_MaterialsEntry {
    return {
      key: isSet(object.key) ? String(object.key) : "",
      value: isSet(object.value) ? Attestation_Material.fromJSON(object.value) : undefined,
    };
  },

  toJSON(message: Attestation_MaterialsEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value ? Attestation_Material.toJSON(message.value) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_MaterialsEntry>, I>>(base?: I): Attestation_MaterialsEntry {
    return Attestation_MaterialsEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_MaterialsEntry>, I>>(object: I): Attestation_MaterialsEntry {
    const message = createBaseAttestation_MaterialsEntry();
    message.key = object.key ?? "";
    message.value = (object.value !== undefined && object.value !== null)
      ? Attestation_Material.fromPartial(object.value)
      : undefined;
    return message;
  },
};

function createBaseAttestation_AnnotationsEntry(): Attestation_AnnotationsEntry {
  return { key: "", value: "" };
}

export const Attestation_AnnotationsEntry = {
  encode(message: Attestation_AnnotationsEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_AnnotationsEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_AnnotationsEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_AnnotationsEntry {
    return { key: isSet(object.key) ? String(object.key) : "", value: isSet(object.value) ? String(object.value) : "" };
  },

  toJSON(message: Attestation_AnnotationsEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_AnnotationsEntry>, I>>(base?: I): Attestation_AnnotationsEntry {
    return Attestation_AnnotationsEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_AnnotationsEntry>, I>>(object: I): Attestation_AnnotationsEntry {
    const message = createBaseAttestation_AnnotationsEntry();
    message.key = object.key ?? "";
    message.value = object.value ?? "";
    return message;
  },
};

function createBaseAttestation_Material(): Attestation_Material {
  return {
    id: "",
    string: undefined,
    containerImage: undefined,
    artifact: undefined,
    sbomArtifact: undefined,
    addedAt: undefined,
    materialType: 0,
    uploadedToCas: false,
    inlineCas: false,
    annotations: {},
    output: false,
    required: false,
  };
}

export const Attestation_Material = {
  encode(message: Attestation_Material, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== "") {
      writer.uint32(98).string(message.id);
    }
    if (message.string !== undefined) {
      Attestation_Material_KeyVal.encode(message.string, writer.uint32(10).fork()).ldelim();
    }
    if (message.containerImage !== undefined) {
      Attestation_Material_ContainerImage.encode(message.containerImage, writer.uint32(18).fork()).ldelim();
    }
    if (message.artifact !== undefined) {
      Attestation_Material_Artifact.encode(message.artifact, writer.uint32(26).fork()).ldelim();
    }
    if (message.sbomArtifact !== undefined) {
      Attestation_Material_SBOMArtifact.encode(message.sbomArtifact, writer.uint32(34).fork()).ldelim();
    }
    if (message.addedAt !== undefined) {
      Timestamp.encode(toTimestamp(message.addedAt), writer.uint32(42).fork()).ldelim();
    }
    if (message.materialType !== 0) {
      writer.uint32(48).int32(message.materialType);
    }
    if (message.uploadedToCas === true) {
      writer.uint32(56).bool(message.uploadedToCas);
    }
    if (message.inlineCas === true) {
      writer.uint32(64).bool(message.inlineCas);
    }
    Object.entries(message.annotations).forEach(([key, value]) => {
      Attestation_Material_AnnotationsEntry.encode({ key: key as any, value }, writer.uint32(74).fork()).ldelim();
    });
    if (message.output === true) {
      writer.uint32(80).bool(message.output);
    }
    if (message.required === true) {
      writer.uint32(88).bool(message.required);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 12:
          if (tag !== 98) {
            break;
          }

          message.id = reader.string();
          continue;
        case 1:
          if (tag !== 10) {
            break;
          }

          message.string = Attestation_Material_KeyVal.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.containerImage = Attestation_Material_ContainerImage.decode(reader, reader.uint32());
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.artifact = Attestation_Material_Artifact.decode(reader, reader.uint32());
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.sbomArtifact = Attestation_Material_SBOMArtifact.decode(reader, reader.uint32());
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.addedAt = fromTimestamp(Timestamp.decode(reader, reader.uint32()));
          continue;
        case 6:
          if (tag !== 48) {
            break;
          }

          message.materialType = reader.int32() as any;
          continue;
        case 7:
          if (tag !== 56) {
            break;
          }

          message.uploadedToCas = reader.bool();
          continue;
        case 8:
          if (tag !== 64) {
            break;
          }

          message.inlineCas = reader.bool();
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          const entry9 = Attestation_Material_AnnotationsEntry.decode(reader, reader.uint32());
          if (entry9.value !== undefined) {
            message.annotations[entry9.key] = entry9.value;
          }
          continue;
        case 10:
          if (tag !== 80) {
            break;
          }

          message.output = reader.bool();
          continue;
        case 11:
          if (tag !== 88) {
            break;
          }

          message.required = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material {
    return {
      id: isSet(object.id) ? String(object.id) : "",
      string: isSet(object.string) ? Attestation_Material_KeyVal.fromJSON(object.string) : undefined,
      containerImage: isSet(object.containerImage)
        ? Attestation_Material_ContainerImage.fromJSON(object.containerImage)
        : undefined,
      artifact: isSet(object.artifact) ? Attestation_Material_Artifact.fromJSON(object.artifact) : undefined,
      sbomArtifact: isSet(object.sbomArtifact)
        ? Attestation_Material_SBOMArtifact.fromJSON(object.sbomArtifact)
        : undefined,
      addedAt: isSet(object.addedAt) ? fromJsonTimestamp(object.addedAt) : undefined,
      materialType: isSet(object.materialType) ? craftingSchema_Material_MaterialTypeFromJSON(object.materialType) : 0,
      uploadedToCas: isSet(object.uploadedToCas) ? Boolean(object.uploadedToCas) : false,
      inlineCas: isSet(object.inlineCas) ? Boolean(object.inlineCas) : false,
      annotations: isObject(object.annotations)
        ? Object.entries(object.annotations).reduce<{ [key: string]: string }>((acc, [key, value]) => {
          acc[key] = String(value);
          return acc;
        }, {})
        : {},
      output: isSet(object.output) ? Boolean(object.output) : false,
      required: isSet(object.required) ? Boolean(object.required) : false,
    };
  },

  toJSON(message: Attestation_Material): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.string !== undefined &&
      (obj.string = message.string ? Attestation_Material_KeyVal.toJSON(message.string) : undefined);
    message.containerImage !== undefined && (obj.containerImage = message.containerImage
      ? Attestation_Material_ContainerImage.toJSON(message.containerImage)
      : undefined);
    message.artifact !== undefined &&
      (obj.artifact = message.artifact ? Attestation_Material_Artifact.toJSON(message.artifact) : undefined);
    message.sbomArtifact !== undefined && (obj.sbomArtifact = message.sbomArtifact
      ? Attestation_Material_SBOMArtifact.toJSON(message.sbomArtifact)
      : undefined);
    message.addedAt !== undefined && (obj.addedAt = message.addedAt.toISOString());
    message.materialType !== undefined &&
      (obj.materialType = craftingSchema_Material_MaterialTypeToJSON(message.materialType));
    message.uploadedToCas !== undefined && (obj.uploadedToCas = message.uploadedToCas);
    message.inlineCas !== undefined && (obj.inlineCas = message.inlineCas);
    obj.annotations = {};
    if (message.annotations) {
      Object.entries(message.annotations).forEach(([k, v]) => {
        obj.annotations[k] = v;
      });
    }
    message.output !== undefined && (obj.output = message.output);
    message.required !== undefined && (obj.required = message.required);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material>, I>>(base?: I): Attestation_Material {
    return Attestation_Material.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material>, I>>(object: I): Attestation_Material {
    const message = createBaseAttestation_Material();
    message.id = object.id ?? "";
    message.string = (object.string !== undefined && object.string !== null)
      ? Attestation_Material_KeyVal.fromPartial(object.string)
      : undefined;
    message.containerImage = (object.containerImage !== undefined && object.containerImage !== null)
      ? Attestation_Material_ContainerImage.fromPartial(object.containerImage)
      : undefined;
    message.artifact = (object.artifact !== undefined && object.artifact !== null)
      ? Attestation_Material_Artifact.fromPartial(object.artifact)
      : undefined;
    message.sbomArtifact = (object.sbomArtifact !== undefined && object.sbomArtifact !== null)
      ? Attestation_Material_SBOMArtifact.fromPartial(object.sbomArtifact)
      : undefined;
    message.addedAt = object.addedAt ?? undefined;
    message.materialType = object.materialType ?? 0;
    message.uploadedToCas = object.uploadedToCas ?? false;
    message.inlineCas = object.inlineCas ?? false;
    message.annotations = Object.entries(object.annotations ?? {}).reduce<{ [key: string]: string }>(
      (acc, [key, value]) => {
        if (value !== undefined) {
          acc[key] = String(value);
        }
        return acc;
      },
      {},
    );
    message.output = object.output ?? false;
    message.required = object.required ?? false;
    return message;
  },
};

function createBaseAttestation_Material_AnnotationsEntry(): Attestation_Material_AnnotationsEntry {
  return { key: "", value: "" };
}

export const Attestation_Material_AnnotationsEntry = {
  encode(message: Attestation_Material_AnnotationsEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material_AnnotationsEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material_AnnotationsEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material_AnnotationsEntry {
    return { key: isSet(object.key) ? String(object.key) : "", value: isSet(object.value) ? String(object.value) : "" };
  },

  toJSON(message: Attestation_Material_AnnotationsEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material_AnnotationsEntry>, I>>(
    base?: I,
  ): Attestation_Material_AnnotationsEntry {
    return Attestation_Material_AnnotationsEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material_AnnotationsEntry>, I>>(
    object: I,
  ): Attestation_Material_AnnotationsEntry {
    const message = createBaseAttestation_Material_AnnotationsEntry();
    message.key = object.key ?? "";
    message.value = object.value ?? "";
    return message;
  },
};

function createBaseAttestation_Material_KeyVal(): Attestation_Material_KeyVal {
  return { id: "", value: "", digest: "" };
}

export const Attestation_Material_KeyVal = {
  encode(message: Attestation_Material_KeyVal, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== "") {
      writer.uint32(10).string(message.id);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    if (message.digest !== "") {
      writer.uint32(26).string(message.digest);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material_KeyVal {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material_KeyVal();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.id = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.digest = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material_KeyVal {
    return {
      id: isSet(object.id) ? String(object.id) : "",
      value: isSet(object.value) ? String(object.value) : "",
      digest: isSet(object.digest) ? String(object.digest) : "",
    };
  },

  toJSON(message: Attestation_Material_KeyVal): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.value !== undefined && (obj.value = message.value);
    message.digest !== undefined && (obj.digest = message.digest);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material_KeyVal>, I>>(base?: I): Attestation_Material_KeyVal {
    return Attestation_Material_KeyVal.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material_KeyVal>, I>>(object: I): Attestation_Material_KeyVal {
    const message = createBaseAttestation_Material_KeyVal();
    message.id = object.id ?? "";
    message.value = object.value ?? "";
    message.digest = object.digest ?? "";
    return message;
  },
};

function createBaseAttestation_Material_ContainerImage(): Attestation_Material_ContainerImage {
  return {
    id: "",
    name: "",
    digest: "",
    isSubject: false,
    tag: "",
    signatureDigest: "",
    signatureProvider: "",
    signature: "",
    hasLatestTag: undefined,
  };
}

export const Attestation_Material_ContainerImage = {
  encode(message: Attestation_Material_ContainerImage, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== "") {
      writer.uint32(10).string(message.id);
    }
    if (message.name !== "") {
      writer.uint32(18).string(message.name);
    }
    if (message.digest !== "") {
      writer.uint32(26).string(message.digest);
    }
    if (message.isSubject === true) {
      writer.uint32(32).bool(message.isSubject);
    }
    if (message.tag !== "") {
      writer.uint32(42).string(message.tag);
    }
    if (message.signatureDigest !== "") {
      writer.uint32(50).string(message.signatureDigest);
    }
    if (message.signatureProvider !== "") {
      writer.uint32(58).string(message.signatureProvider);
    }
    if (message.signature !== "") {
      writer.uint32(66).string(message.signature);
    }
    if (message.hasLatestTag !== undefined) {
      BoolValue.encode({ value: message.hasLatestTag! }, writer.uint32(74).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material_ContainerImage {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material_ContainerImage();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.id = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.name = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.digest = reader.string();
          continue;
        case 4:
          if (tag !== 32) {
            break;
          }

          message.isSubject = reader.bool();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.tag = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.signatureDigest = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.signatureProvider = reader.string();
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.signature = reader.string();
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          message.hasLatestTag = BoolValue.decode(reader, reader.uint32()).value;
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material_ContainerImage {
    return {
      id: isSet(object.id) ? String(object.id) : "",
      name: isSet(object.name) ? String(object.name) : "",
      digest: isSet(object.digest) ? String(object.digest) : "",
      isSubject: isSet(object.isSubject) ? Boolean(object.isSubject) : false,
      tag: isSet(object.tag) ? String(object.tag) : "",
      signatureDigest: isSet(object.signatureDigest) ? String(object.signatureDigest) : "",
      signatureProvider: isSet(object.signatureProvider) ? String(object.signatureProvider) : "",
      signature: isSet(object.signature) ? String(object.signature) : "",
      hasLatestTag: isSet(object.hasLatestTag) ? Boolean(object.hasLatestTag) : undefined,
    };
  },

  toJSON(message: Attestation_Material_ContainerImage): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.name !== undefined && (obj.name = message.name);
    message.digest !== undefined && (obj.digest = message.digest);
    message.isSubject !== undefined && (obj.isSubject = message.isSubject);
    message.tag !== undefined && (obj.tag = message.tag);
    message.signatureDigest !== undefined && (obj.signatureDigest = message.signatureDigest);
    message.signatureProvider !== undefined && (obj.signatureProvider = message.signatureProvider);
    message.signature !== undefined && (obj.signature = message.signature);
    message.hasLatestTag !== undefined && (obj.hasLatestTag = message.hasLatestTag);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material_ContainerImage>, I>>(
    base?: I,
  ): Attestation_Material_ContainerImage {
    return Attestation_Material_ContainerImage.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material_ContainerImage>, I>>(
    object: I,
  ): Attestation_Material_ContainerImage {
    const message = createBaseAttestation_Material_ContainerImage();
    message.id = object.id ?? "";
    message.name = object.name ?? "";
    message.digest = object.digest ?? "";
    message.isSubject = object.isSubject ?? false;
    message.tag = object.tag ?? "";
    message.signatureDigest = object.signatureDigest ?? "";
    message.signatureProvider = object.signatureProvider ?? "";
    message.signature = object.signature ?? "";
    message.hasLatestTag = object.hasLatestTag ?? undefined;
    return message;
  },
};

function createBaseAttestation_Material_Artifact(): Attestation_Material_Artifact {
  return { id: "", name: "", digest: "", isSubject: false, content: new Uint8Array(0) };
}

export const Attestation_Material_Artifact = {
  encode(message: Attestation_Material_Artifact, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== "") {
      writer.uint32(10).string(message.id);
    }
    if (message.name !== "") {
      writer.uint32(18).string(message.name);
    }
    if (message.digest !== "") {
      writer.uint32(26).string(message.digest);
    }
    if (message.isSubject === true) {
      writer.uint32(32).bool(message.isSubject);
    }
    if (message.content.length !== 0) {
      writer.uint32(42).bytes(message.content);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material_Artifact {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material_Artifact();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.id = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.name = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.digest = reader.string();
          continue;
        case 4:
          if (tag !== 32) {
            break;
          }

          message.isSubject = reader.bool();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.content = reader.bytes();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material_Artifact {
    return {
      id: isSet(object.id) ? String(object.id) : "",
      name: isSet(object.name) ? String(object.name) : "",
      digest: isSet(object.digest) ? String(object.digest) : "",
      isSubject: isSet(object.isSubject) ? Boolean(object.isSubject) : false,
      content: isSet(object.content) ? bytesFromBase64(object.content) : new Uint8Array(0),
    };
  },

  toJSON(message: Attestation_Material_Artifact): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.name !== undefined && (obj.name = message.name);
    message.digest !== undefined && (obj.digest = message.digest);
    message.isSubject !== undefined && (obj.isSubject = message.isSubject);
    message.content !== undefined &&
      (obj.content = base64FromBytes(message.content !== undefined ? message.content : new Uint8Array(0)));
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material_Artifact>, I>>(base?: I): Attestation_Material_Artifact {
    return Attestation_Material_Artifact.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material_Artifact>, I>>(
    object: I,
  ): Attestation_Material_Artifact {
    const message = createBaseAttestation_Material_Artifact();
    message.id = object.id ?? "";
    message.name = object.name ?? "";
    message.digest = object.digest ?? "";
    message.isSubject = object.isSubject ?? false;
    message.content = object.content ?? new Uint8Array(0);
    return message;
  },
};

function createBaseAttestation_Material_SBOMArtifact(): Attestation_Material_SBOMArtifact {
  return { artifact: undefined, mainComponent: undefined };
}

export const Attestation_Material_SBOMArtifact = {
  encode(message: Attestation_Material_SBOMArtifact, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.artifact !== undefined) {
      Attestation_Material_Artifact.encode(message.artifact, writer.uint32(10).fork()).ldelim();
    }
    if (message.mainComponent !== undefined) {
      Attestation_Material_SBOMArtifact_MainComponent.encode(message.mainComponent, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material_SBOMArtifact {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material_SBOMArtifact();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.artifact = Attestation_Material_Artifact.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.mainComponent = Attestation_Material_SBOMArtifact_MainComponent.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material_SBOMArtifact {
    return {
      artifact: isSet(object.artifact) ? Attestation_Material_Artifact.fromJSON(object.artifact) : undefined,
      mainComponent: isSet(object.mainComponent)
        ? Attestation_Material_SBOMArtifact_MainComponent.fromJSON(object.mainComponent)
        : undefined,
    };
  },

  toJSON(message: Attestation_Material_SBOMArtifact): unknown {
    const obj: any = {};
    message.artifact !== undefined &&
      (obj.artifact = message.artifact ? Attestation_Material_Artifact.toJSON(message.artifact) : undefined);
    message.mainComponent !== undefined && (obj.mainComponent = message.mainComponent
      ? Attestation_Material_SBOMArtifact_MainComponent.toJSON(message.mainComponent)
      : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material_SBOMArtifact>, I>>(
    base?: I,
  ): Attestation_Material_SBOMArtifact {
    return Attestation_Material_SBOMArtifact.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material_SBOMArtifact>, I>>(
    object: I,
  ): Attestation_Material_SBOMArtifact {
    const message = createBaseAttestation_Material_SBOMArtifact();
    message.artifact = (object.artifact !== undefined && object.artifact !== null)
      ? Attestation_Material_Artifact.fromPartial(object.artifact)
      : undefined;
    message.mainComponent = (object.mainComponent !== undefined && object.mainComponent !== null)
      ? Attestation_Material_SBOMArtifact_MainComponent.fromPartial(object.mainComponent)
      : undefined;
    return message;
  },
};

function createBaseAttestation_Material_SBOMArtifact_MainComponent(): Attestation_Material_SBOMArtifact_MainComponent {
  return { name: "", version: "", kind: "" };
}

export const Attestation_Material_SBOMArtifact_MainComponent = {
  encode(
    message: Attestation_Material_SBOMArtifact_MainComponent,
    writer: _m0.Writer = _m0.Writer.create(),
  ): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.version !== "") {
      writer.uint32(18).string(message.version);
    }
    if (message.kind !== "") {
      writer.uint32(26).string(message.kind);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Material_SBOMArtifact_MainComponent {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Material_SBOMArtifact_MainComponent();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.name = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.version = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.kind = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Material_SBOMArtifact_MainComponent {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      version: isSet(object.version) ? String(object.version) : "",
      kind: isSet(object.kind) ? String(object.kind) : "",
    };
  },

  toJSON(message: Attestation_Material_SBOMArtifact_MainComponent): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.version !== undefined && (obj.version = message.version);
    message.kind !== undefined && (obj.kind = message.kind);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Material_SBOMArtifact_MainComponent>, I>>(
    base?: I,
  ): Attestation_Material_SBOMArtifact_MainComponent {
    return Attestation_Material_SBOMArtifact_MainComponent.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Material_SBOMArtifact_MainComponent>, I>>(
    object: I,
  ): Attestation_Material_SBOMArtifact_MainComponent {
    const message = createBaseAttestation_Material_SBOMArtifact_MainComponent();
    message.name = object.name ?? "";
    message.version = object.version ?? "";
    message.kind = object.kind ?? "";
    return message;
  },
};

function createBaseAttestation_EnvVarsEntry(): Attestation_EnvVarsEntry {
  return { key: "", value: "" };
}

export const Attestation_EnvVarsEntry = {
  encode(message: Attestation_EnvVarsEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_EnvVarsEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_EnvVarsEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_EnvVarsEntry {
    return { key: isSet(object.key) ? String(object.key) : "", value: isSet(object.value) ? String(object.value) : "" };
  },

  toJSON(message: Attestation_EnvVarsEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_EnvVarsEntry>, I>>(base?: I): Attestation_EnvVarsEntry {
    return Attestation_EnvVarsEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_EnvVarsEntry>, I>>(object: I): Attestation_EnvVarsEntry {
    const message = createBaseAttestation_EnvVarsEntry();
    message.key = object.key ?? "";
    message.value = object.value ?? "";
    return message;
  },
};

function createBaseAttestation_Auth(): Attestation_Auth {
  return { type: 0, id: "", name: "", subject: "" };
}

export const Attestation_Auth = {
  encode(message: Attestation_Auth, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.type !== 0) {
      writer.uint32(8).int32(message.type);
    }
    if (message.id !== "") {
      writer.uint32(18).string(message.id);
    }
    if (message.name !== "") {
      writer.uint32(26).string(message.name);
    }
    if (message.subject !== "") {
      writer.uint32(34).string(message.subject);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_Auth {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_Auth();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.type = reader.int32() as any;
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.id = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.name = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.subject = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_Auth {
    return {
      type: isSet(object.type) ? attestation_Auth_AuthTypeFromJSON(object.type) : 0,
      id: isSet(object.id) ? String(object.id) : "",
      name: isSet(object.name) ? String(object.name) : "",
      subject: isSet(object.subject) ? String(object.subject) : "",
    };
  },

  toJSON(message: Attestation_Auth): unknown {
    const obj: any = {};
    message.type !== undefined && (obj.type = attestation_Auth_AuthTypeToJSON(message.type));
    message.id !== undefined && (obj.id = message.id);
    message.name !== undefined && (obj.name = message.name);
    message.subject !== undefined && (obj.subject = message.subject);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_Auth>, I>>(base?: I): Attestation_Auth {
    return Attestation_Auth.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_Auth>, I>>(object: I): Attestation_Auth {
    const message = createBaseAttestation_Auth();
    message.type = object.type ?? 0;
    message.id = object.id ?? "";
    message.name = object.name ?? "";
    message.subject = object.subject ?? "";
    return message;
  },
};

function createBaseAttestation_CASBackend(): Attestation_CASBackend {
  return { casBackendId: "", casBackendName: "", fallback: false };
}

export const Attestation_CASBackend = {
  encode(message: Attestation_CASBackend, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.casBackendId !== "") {
      writer.uint32(10).string(message.casBackendId);
    }
    if (message.casBackendName !== "") {
      writer.uint32(18).string(message.casBackendName);
    }
    if (message.fallback === true) {
      writer.uint32(24).bool(message.fallback);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_CASBackend {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_CASBackend();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.casBackendId = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.casBackendName = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.fallback = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_CASBackend {
    return {
      casBackendId: isSet(object.casBackendId) ? String(object.casBackendId) : "",
      casBackendName: isSet(object.casBackendName) ? String(object.casBackendName) : "",
      fallback: isSet(object.fallback) ? Boolean(object.fallback) : false,
    };
  },

  toJSON(message: Attestation_CASBackend): unknown {
    const obj: any = {};
    message.casBackendId !== undefined && (obj.casBackendId = message.casBackendId);
    message.casBackendName !== undefined && (obj.casBackendName = message.casBackendName);
    message.fallback !== undefined && (obj.fallback = message.fallback);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_CASBackend>, I>>(base?: I): Attestation_CASBackend {
    return Attestation_CASBackend.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_CASBackend>, I>>(object: I): Attestation_CASBackend {
    const message = createBaseAttestation_CASBackend();
    message.casBackendId = object.casBackendId ?? "";
    message.casBackendName = object.casBackendName ?? "";
    message.fallback = object.fallback ?? false;
    return message;
  },
};

function createBaseAttestation_SigningOptions(): Attestation_SigningOptions {
  return { timestampAuthorityUrl: "", signingCa: "" };
}

export const Attestation_SigningOptions = {
  encode(message: Attestation_SigningOptions, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.timestampAuthorityUrl !== "") {
      writer.uint32(10).string(message.timestampAuthorityUrl);
    }
    if (message.signingCa !== "") {
      writer.uint32(18).string(message.signingCa);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Attestation_SigningOptions {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestation_SigningOptions();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.timestampAuthorityUrl = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.signingCa = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Attestation_SigningOptions {
    return {
      timestampAuthorityUrl: isSet(object.timestampAuthorityUrl) ? String(object.timestampAuthorityUrl) : "",
      signingCa: isSet(object.signingCa) ? String(object.signingCa) : "",
    };
  },

  toJSON(message: Attestation_SigningOptions): unknown {
    const obj: any = {};
    message.timestampAuthorityUrl !== undefined && (obj.timestampAuthorityUrl = message.timestampAuthorityUrl);
    message.signingCa !== undefined && (obj.signingCa = message.signingCa);
    return obj;
  },

  create<I extends Exact<DeepPartial<Attestation_SigningOptions>, I>>(base?: I): Attestation_SigningOptions {
    return Attestation_SigningOptions.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Attestation_SigningOptions>, I>>(object: I): Attestation_SigningOptions {
    const message = createBaseAttestation_SigningOptions();
    message.timestampAuthorityUrl = object.timestampAuthorityUrl ?? "";
    message.signingCa = object.signingCa ?? "";
    return message;
  },
};

function createBaseRunnerEnvironment(): RunnerEnvironment {
  return { workflowFilePath: "", environment: "", authenticated: false, type: 0, url: "" };
}

export const RunnerEnvironment = {
  encode(message: RunnerEnvironment, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowFilePath !== "") {
      writer.uint32(10).string(message.workflowFilePath);
    }
    if (message.environment !== "") {
      writer.uint32(18).string(message.environment);
    }
    if (message.authenticated === true) {
      writer.uint32(24).bool(message.authenticated);
    }
    if (message.type !== 0) {
      writer.uint32(32).int32(message.type);
    }
    if (message.url !== "") {
      writer.uint32(42).string(message.url);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): RunnerEnvironment {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseRunnerEnvironment();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowFilePath = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.environment = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.authenticated = reader.bool();
          continue;
        case 4:
          if (tag !== 32) {
            break;
          }

          message.type = reader.int32() as any;
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.url = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): RunnerEnvironment {
    return {
      workflowFilePath: isSet(object.workflowFilePath) ? String(object.workflowFilePath) : "",
      environment: isSet(object.environment) ? String(object.environment) : "",
      authenticated: isSet(object.authenticated) ? Boolean(object.authenticated) : false,
      type: isSet(object.type) ? craftingSchema_Runner_RunnerTypeFromJSON(object.type) : 0,
      url: isSet(object.url) ? String(object.url) : "",
    };
  },

  toJSON(message: RunnerEnvironment): unknown {
    const obj: any = {};
    message.workflowFilePath !== undefined && (obj.workflowFilePath = message.workflowFilePath);
    message.environment !== undefined && (obj.environment = message.environment);
    message.authenticated !== undefined && (obj.authenticated = message.authenticated);
    message.type !== undefined && (obj.type = craftingSchema_Runner_RunnerTypeToJSON(message.type));
    message.url !== undefined && (obj.url = message.url);
    return obj;
  },

  create<I extends Exact<DeepPartial<RunnerEnvironment>, I>>(base?: I): RunnerEnvironment {
    return RunnerEnvironment.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<RunnerEnvironment>, I>>(object: I): RunnerEnvironment {
    const message = createBaseRunnerEnvironment();
    message.workflowFilePath = object.workflowFilePath ?? "";
    message.environment = object.environment ?? "";
    message.authenticated = object.authenticated ?? false;
    message.type = object.type ?? 0;
    message.url = object.url ?? "";
    return message;
  },
};

function createBasePolicyEvaluation(): PolicyEvaluation {
  return {
    name: "",
    materialName: "",
    body: "",
    sources: [],
    referenceDigest: "",
    referenceName: "",
    description: "",
    annotations: {},
    violations: [],
    with: {},
    type: 0,
    skipped: false,
    skipReasons: [],
    policyReference: undefined,
    groupReference: undefined,
    requirements: [],
    rawResults: [],
    gate: false,
    runtimeInputOverrides: [],
  };
}

export const PolicyEvaluation = {
  encode(message: PolicyEvaluation, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.materialName !== "") {
      writer.uint32(18).string(message.materialName);
    }
    if (message.body !== "") {
      writer.uint32(26).string(message.body);
    }
    for (const v of message.sources) {
      writer.uint32(98).string(v!);
    }
    if (message.referenceDigest !== "") {
      writer.uint32(82).string(message.referenceDigest);
    }
    if (message.referenceName !== "") {
      writer.uint32(90).string(message.referenceName);
    }
    if (message.description !== "") {
      writer.uint32(42).string(message.description);
    }
    Object.entries(message.annotations).forEach(([key, value]) => {
      PolicyEvaluation_AnnotationsEntry.encode({ key: key as any, value }, writer.uint32(50).fork()).ldelim();
    });
    for (const v of message.violations) {
      PolicyEvaluation_Violation.encode(v!, writer.uint32(34).fork()).ldelim();
    }
    Object.entries(message.with).forEach(([key, value]) => {
      PolicyEvaluation_WithEntry.encode({ key: key as any, value }, writer.uint32(58).fork()).ldelim();
    });
    if (message.type !== 0) {
      writer.uint32(64).int32(message.type);
    }
    if (message.skipped === true) {
      writer.uint32(104).bool(message.skipped);
    }
    for (const v of message.skipReasons) {
      writer.uint32(114).string(v!);
    }
    if (message.policyReference !== undefined) {
      PolicyEvaluation_Reference.encode(message.policyReference, writer.uint32(122).fork()).ldelim();
    }
    if (message.groupReference !== undefined) {
      PolicyEvaluation_Reference.encode(message.groupReference, writer.uint32(130).fork()).ldelim();
    }
    for (const v of message.requirements) {
      writer.uint32(138).string(v!);
    }
    for (const v of message.rawResults) {
      PolicyEvaluation_RawResult.encode(v!, writer.uint32(146).fork()).ldelim();
    }
    if (message.gate === true) {
      writer.uint32(152).bool(message.gate);
    }
    for (const v of message.runtimeInputOverrides) {
      writer.uint32(162).string(v!);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluation {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluation();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.name = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.materialName = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.body = reader.string();
          continue;
        case 12:
          if (tag !== 98) {
            break;
          }

          message.sources.push(reader.string());
          continue;
        case 10:
          if (tag !== 82) {
            break;
          }

          message.referenceDigest = reader.string();
          continue;
        case 11:
          if (tag !== 90) {
            break;
          }

          message.referenceName = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.description = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          const entry6 = PolicyEvaluation_AnnotationsEntry.decode(reader, reader.uint32());
          if (entry6.value !== undefined) {
            message.annotations[entry6.key] = entry6.value;
          }
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.violations.push(PolicyEvaluation_Violation.decode(reader, reader.uint32()));
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          const entry7 = PolicyEvaluation_WithEntry.decode(reader, reader.uint32());
          if (entry7.value !== undefined) {
            message.with[entry7.key] = entry7.value;
          }
          continue;
        case 8:
          if (tag !== 64) {
            break;
          }

          message.type = reader.int32() as any;
          continue;
        case 13:
          if (tag !== 104) {
            break;
          }

          message.skipped = reader.bool();
          continue;
        case 14:
          if (tag !== 114) {
            break;
          }

          message.skipReasons.push(reader.string());
          continue;
        case 15:
          if (tag !== 122) {
            break;
          }

          message.policyReference = PolicyEvaluation_Reference.decode(reader, reader.uint32());
          continue;
        case 16:
          if (tag !== 130) {
            break;
          }

          message.groupReference = PolicyEvaluation_Reference.decode(reader, reader.uint32());
          continue;
        case 17:
          if (tag !== 138) {
            break;
          }

          message.requirements.push(reader.string());
          continue;
        case 18:
          if (tag !== 146) {
            break;
          }

          message.rawResults.push(PolicyEvaluation_RawResult.decode(reader, reader.uint32()));
          continue;
        case 19:
          if (tag !== 152) {
            break;
          }

          message.gate = reader.bool();
          continue;
        case 20:
          if (tag !== 162) {
            break;
          }

          message.runtimeInputOverrides.push(reader.string());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluation {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      materialName: isSet(object.materialName) ? String(object.materialName) : "",
      body: isSet(object.body) ? String(object.body) : "",
      sources: Array.isArray(object?.sources) ? object.sources.map((e: any) => String(e)) : [],
      referenceDigest: isSet(object.referenceDigest) ? String(object.referenceDigest) : "",
      referenceName: isSet(object.referenceName) ? String(object.referenceName) : "",
      description: isSet(object.description) ? String(object.description) : "",
      annotations: isObject(object.annotations)
        ? Object.entries(object.annotations).reduce<{ [key: string]: string }>((acc, [key, value]) => {
          acc[key] = String(value);
          return acc;
        }, {})
        : {},
      violations: Array.isArray(object?.violations)
        ? object.violations.map((e: any) => PolicyEvaluation_Violation.fromJSON(e))
        : [],
      with: isObject(object.with)
        ? Object.entries(object.with).reduce<{ [key: string]: string }>((acc, [key, value]) => {
          acc[key] = String(value);
          return acc;
        }, {})
        : {},
      type: isSet(object.type) ? craftingSchema_Material_MaterialTypeFromJSON(object.type) : 0,
      skipped: isSet(object.skipped) ? Boolean(object.skipped) : false,
      skipReasons: Array.isArray(object?.skipReasons) ? object.skipReasons.map((e: any) => String(e)) : [],
      policyReference: isSet(object.policyReference)
        ? PolicyEvaluation_Reference.fromJSON(object.policyReference)
        : undefined,
      groupReference: isSet(object.groupReference)
        ? PolicyEvaluation_Reference.fromJSON(object.groupReference)
        : undefined,
      requirements: Array.isArray(object?.requirements)
        ? object.requirements.map((e: any) => String(e))
        : [],
      rawResults: Array.isArray(object?.rawResults)
        ? object.rawResults.map((e: any) => PolicyEvaluation_RawResult.fromJSON(e))
        : [],
      gate: isSet(object.gate) ? Boolean(object.gate) : false,
      runtimeInputOverrides: Array.isArray(object?.runtimeInputOverrides)
        ? object.runtimeInputOverrides.map((e: any) => String(e))
        : [],
    };
  },

  toJSON(message: PolicyEvaluation): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.materialName !== undefined && (obj.materialName = message.materialName);
    message.body !== undefined && (obj.body = message.body);
    if (message.sources) {
      obj.sources = message.sources.map((e) => e);
    } else {
      obj.sources = [];
    }
    message.referenceDigest !== undefined && (obj.referenceDigest = message.referenceDigest);
    message.referenceName !== undefined && (obj.referenceName = message.referenceName);
    message.description !== undefined && (obj.description = message.description);
    obj.annotations = {};
    if (message.annotations) {
      Object.entries(message.annotations).forEach(([k, v]) => {
        obj.annotations[k] = v;
      });
    }
    if (message.violations) {
      obj.violations = message.violations.map((e) => e ? PolicyEvaluation_Violation.toJSON(e) : undefined);
    } else {
      obj.violations = [];
    }
    obj.with = {};
    if (message.with) {
      Object.entries(message.with).forEach(([k, v]) => {
        obj.with[k] = v;
      });
    }
    message.type !== undefined && (obj.type = craftingSchema_Material_MaterialTypeToJSON(message.type));
    message.skipped !== undefined && (obj.skipped = message.skipped);
    if (message.skipReasons) {
      obj.skipReasons = message.skipReasons.map((e) => e);
    } else {
      obj.skipReasons = [];
    }
    message.policyReference !== undefined && (obj.policyReference = message.policyReference
      ? PolicyEvaluation_Reference.toJSON(message.policyReference)
      : undefined);
    message.groupReference !== undefined && (obj.groupReference = message.groupReference
      ? PolicyEvaluation_Reference.toJSON(message.groupReference)
      : undefined);
    if (message.requirements) {
      obj.requirements = message.requirements.map((e) => e);
    } else {
      obj.requirements = [];
    }
    if (message.rawResults) {
      obj.rawResults = message.rawResults.map((e) => e ? PolicyEvaluation_RawResult.toJSON(e) : undefined);
    } else {
      obj.rawResults = [];
    }
    message.gate !== undefined && (obj.gate = message.gate);
    if (message.runtimeInputOverrides) {
      obj.runtimeInputOverrides = message.runtimeInputOverrides.map((e) => e);
    } else {
      obj.runtimeInputOverrides = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluation>, I>>(base?: I): PolicyEvaluation {
    return PolicyEvaluation.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluation>, I>>(object: I): PolicyEvaluation {
    const message = createBasePolicyEvaluation();
    message.name = object.name ?? "";
    message.materialName = object.materialName ?? "";
    message.body = object.body ?? "";
    message.sources = object.sources?.map((e) => e) || [];
    message.referenceDigest = object.referenceDigest ?? "";
    message.referenceName = object.referenceName ?? "";
    message.description = object.description ?? "";
    message.annotations = Object.entries(object.annotations ?? {}).reduce<{ [key: string]: string }>(
      (acc, [key, value]) => {
        if (value !== undefined) {
          acc[key] = String(value);
        }
        return acc;
      },
      {},
    );
    message.violations = object.violations?.map((e) => PolicyEvaluation_Violation.fromPartial(e)) || [];
    message.with = Object.entries(object.with ?? {}).reduce<{ [key: string]: string }>((acc, [key, value]) => {
      if (value !== undefined) {
        acc[key] = String(value);
      }
      return acc;
    }, {});
    message.type = object.type ?? 0;
    message.skipped = object.skipped ?? false;
    message.skipReasons = object.skipReasons?.map((e) => e) || [];
    message.policyReference = (object.policyReference !== undefined && object.policyReference !== null)
      ? PolicyEvaluation_Reference.fromPartial(object.policyReference)
      : undefined;
    message.groupReference = (object.groupReference !== undefined && object.groupReference !== null)
      ? PolicyEvaluation_Reference.fromPartial(object.groupReference)
      : undefined;
    message.requirements = object.requirements?.map((e) => e) || [];
    message.rawResults = object.rawResults?.map((e) => PolicyEvaluation_RawResult.fromPartial(e)) || [];
    message.gate = object.gate ?? false;
    message.runtimeInputOverrides = object.runtimeInputOverrides?.map((e) => e) || [];
    return message;
  },
};

function createBasePolicyEvaluation_AnnotationsEntry(): PolicyEvaluation_AnnotationsEntry {
  return { key: "", value: "" };
}

export const PolicyEvaluation_AnnotationsEntry = {
  encode(message: PolicyEvaluation_AnnotationsEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluation_AnnotationsEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluation_AnnotationsEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluation_AnnotationsEntry {
    return { key: isSet(object.key) ? String(object.key) : "", value: isSet(object.value) ? String(object.value) : "" };
  },

  toJSON(message: PolicyEvaluation_AnnotationsEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluation_AnnotationsEntry>, I>>(
    base?: I,
  ): PolicyEvaluation_AnnotationsEntry {
    return PolicyEvaluation_AnnotationsEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluation_AnnotationsEntry>, I>>(
    object: I,
  ): PolicyEvaluation_AnnotationsEntry {
    const message = createBasePolicyEvaluation_AnnotationsEntry();
    message.key = object.key ?? "";
    message.value = object.value ?? "";
    return message;
  },
};

function createBasePolicyEvaluation_WithEntry(): PolicyEvaluation_WithEntry {
  return { key: "", value: "" };
}

export const PolicyEvaluation_WithEntry = {
  encode(message: PolicyEvaluation_WithEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluation_WithEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluation_WithEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluation_WithEntry {
    return { key: isSet(object.key) ? String(object.key) : "", value: isSet(object.value) ? String(object.value) : "" };
  },

  toJSON(message: PolicyEvaluation_WithEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluation_WithEntry>, I>>(base?: I): PolicyEvaluation_WithEntry {
    return PolicyEvaluation_WithEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluation_WithEntry>, I>>(object: I): PolicyEvaluation_WithEntry {
    const message = createBasePolicyEvaluation_WithEntry();
    message.key = object.key ?? "";
    message.value = object.value ?? "";
    return message;
  },
};

function createBasePolicyEvaluation_Violation(): PolicyEvaluation_Violation {
  return {
    subject: "",
    message: "",
    vulnerability: undefined,
    sast: undefined,
    licenseViolation: undefined,
    suppress: false,
  };
}

export const PolicyEvaluation_Violation = {
  encode(message: PolicyEvaluation_Violation, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.subject !== "") {
      writer.uint32(10).string(message.subject);
    }
    if (message.message !== "") {
      writer.uint32(18).string(message.message);
    }
    if (message.vulnerability !== undefined) {
      PolicyVulnerabilityFinding.encode(message.vulnerability, writer.uint32(26).fork()).ldelim();
    }
    if (message.sast !== undefined) {
      PolicySASTFinding.encode(message.sast, writer.uint32(34).fork()).ldelim();
    }
    if (message.licenseViolation !== undefined) {
      PolicyLicenseViolationFinding.encode(message.licenseViolation, writer.uint32(42).fork()).ldelim();
    }
    if (message.suppress === true) {
      writer.uint32(48).bool(message.suppress);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluation_Violation {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluation_Violation();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.subject = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.message = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.vulnerability = PolicyVulnerabilityFinding.decode(reader, reader.uint32());
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.sast = PolicySASTFinding.decode(reader, reader.uint32());
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.licenseViolation = PolicyLicenseViolationFinding.decode(reader, reader.uint32());
          continue;
        case 6:
          if (tag !== 48) {
            break;
          }

          message.suppress = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluation_Violation {
    return {
      subject: isSet(object.subject) ? String(object.subject) : "",
      message: isSet(object.message) ? String(object.message) : "",
      vulnerability: isSet(object.vulnerability)
        ? PolicyVulnerabilityFinding.fromJSON(object.vulnerability)
        : undefined,
      sast: isSet(object.sast) ? PolicySASTFinding.fromJSON(object.sast) : undefined,
      licenseViolation: isSet(object.licenseViolation)
        ? PolicyLicenseViolationFinding.fromJSON(object.licenseViolation)
        : undefined,
      suppress: isSet(object.suppress) ? Boolean(object.suppress) : false,
    };
  },

  toJSON(message: PolicyEvaluation_Violation): unknown {
    const obj: any = {};
    message.subject !== undefined && (obj.subject = message.subject);
    message.message !== undefined && (obj.message = message.message);
    message.vulnerability !== undefined &&
      (obj.vulnerability = message.vulnerability
        ? PolicyVulnerabilityFinding.toJSON(message.vulnerability)
        : undefined);
    message.sast !== undefined && (obj.sast = message.sast ? PolicySASTFinding.toJSON(message.sast) : undefined);
    message.licenseViolation !== undefined && (obj.licenseViolation = message.licenseViolation
      ? PolicyLicenseViolationFinding.toJSON(message.licenseViolation)
      : undefined);
    message.suppress !== undefined && (obj.suppress = message.suppress);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluation_Violation>, I>>(base?: I): PolicyEvaluation_Violation {
    return PolicyEvaluation_Violation.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluation_Violation>, I>>(object: I): PolicyEvaluation_Violation {
    const message = createBasePolicyEvaluation_Violation();
    message.subject = object.subject ?? "";
    message.message = object.message ?? "";
    message.vulnerability = (object.vulnerability !== undefined && object.vulnerability !== null)
      ? PolicyVulnerabilityFinding.fromPartial(object.vulnerability)
      : undefined;
    message.sast = (object.sast !== undefined && object.sast !== null)
      ? PolicySASTFinding.fromPartial(object.sast)
      : undefined;
    message.licenseViolation = (object.licenseViolation !== undefined && object.licenseViolation !== null)
      ? PolicyLicenseViolationFinding.fromPartial(object.licenseViolation)
      : undefined;
    message.suppress = object.suppress ?? false;
    return message;
  },
};

function createBasePolicyEvaluation_Reference(): PolicyEvaluation_Reference {
  return { name: "", digest: "", uri: "", orgName: "" };
}

export const PolicyEvaluation_Reference = {
  encode(message: PolicyEvaluation_Reference, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.digest !== "") {
      writer.uint32(18).string(message.digest);
    }
    if (message.uri !== "") {
      writer.uint32(26).string(message.uri);
    }
    if (message.orgName !== "") {
      writer.uint32(34).string(message.orgName);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluation_Reference {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluation_Reference();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.name = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.digest = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.uri = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.orgName = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluation_Reference {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      digest: isSet(object.digest) ? String(object.digest) : "",
      uri: isSet(object.uri) ? String(object.uri) : "",
      orgName: isSet(object.orgName) ? String(object.orgName) : "",
    };
  },

  toJSON(message: PolicyEvaluation_Reference): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.digest !== undefined && (obj.digest = message.digest);
    message.uri !== undefined && (obj.uri = message.uri);
    message.orgName !== undefined && (obj.orgName = message.orgName);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluation_Reference>, I>>(base?: I): PolicyEvaluation_Reference {
    return PolicyEvaluation_Reference.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluation_Reference>, I>>(object: I): PolicyEvaluation_Reference {
    const message = createBasePolicyEvaluation_Reference();
    message.name = object.name ?? "";
    message.digest = object.digest ?? "";
    message.uri = object.uri ?? "";
    message.orgName = object.orgName ?? "";
    return message;
  },
};

function createBasePolicyEvaluation_RawResult(): PolicyEvaluation_RawResult {
  return { input: new Uint8Array(0), output: new Uint8Array(0) };
}

export const PolicyEvaluation_RawResult = {
  encode(message: PolicyEvaluation_RawResult, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.input.length !== 0) {
      writer.uint32(10).bytes(message.input);
    }
    if (message.output.length !== 0) {
      writer.uint32(18).bytes(message.output);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluation_RawResult {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluation_RawResult();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.input = reader.bytes();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.output = reader.bytes();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluation_RawResult {
    return {
      input: isSet(object.input) ? bytesFromBase64(object.input) : new Uint8Array(0),
      output: isSet(object.output) ? bytesFromBase64(object.output) : new Uint8Array(0),
    };
  },

  toJSON(message: PolicyEvaluation_RawResult): unknown {
    const obj: any = {};
    message.input !== undefined &&
      (obj.input = base64FromBytes(message.input !== undefined ? message.input : new Uint8Array(0)));
    message.output !== undefined &&
      (obj.output = base64FromBytes(message.output !== undefined ? message.output : new Uint8Array(0)));
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluation_RawResult>, I>>(base?: I): PolicyEvaluation_RawResult {
    return PolicyEvaluation_RawResult.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluation_RawResult>, I>>(object: I): PolicyEvaluation_RawResult {
    const message = createBasePolicyEvaluation_RawResult();
    message.input = object.input ?? new Uint8Array(0);
    message.output = object.output ?? new Uint8Array(0);
    return message;
  },
};

function createBasePolicyEvaluationBundle(): PolicyEvaluationBundle {
  return { evaluations: [] };
}

export const PolicyEvaluationBundle = {
  encode(message: PolicyEvaluationBundle, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    for (const v of message.evaluations) {
      PolicyEvaluation.encode(v!, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyEvaluationBundle {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyEvaluationBundle();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.evaluations.push(PolicyEvaluation.decode(reader, reader.uint32()));
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyEvaluationBundle {
    return {
      evaluations: Array.isArray(object?.evaluations)
        ? object.evaluations.map((e: any) => PolicyEvaluation.fromJSON(e))
        : [],
    };
  },

  toJSON(message: PolicyEvaluationBundle): unknown {
    const obj: any = {};
    if (message.evaluations) {
      obj.evaluations = message.evaluations.map((e) => e ? PolicyEvaluation.toJSON(e) : undefined);
    } else {
      obj.evaluations = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyEvaluationBundle>, I>>(base?: I): PolicyEvaluationBundle {
    return PolicyEvaluationBundle.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyEvaluationBundle>, I>>(object: I): PolicyEvaluationBundle {
    const message = createBasePolicyEvaluationBundle();
    message.evaluations = object.evaluations?.map((e) => PolicyEvaluation.fromPartial(e)) || [];
    return message;
  },
};

function createBasePolicyVulnerabilityFinding(): PolicyVulnerabilityFinding {
  return {
    message: "",
    externalId: "",
    packagePurl: "",
    severity: "",
    cvssV3Score: 0,
    cwes: [],
    recommendation: "",
    description: "",
    fixedVersion: "",
    assessment: undefined,
    location: "",
  };
}

export const PolicyVulnerabilityFinding = {
  encode(message: PolicyVulnerabilityFinding, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.message !== "") {
      writer.uint32(10).string(message.message);
    }
    if (message.externalId !== "") {
      writer.uint32(18).string(message.externalId);
    }
    if (message.packagePurl !== "") {
      writer.uint32(26).string(message.packagePurl);
    }
    if (message.severity !== "") {
      writer.uint32(34).string(message.severity);
    }
    if (message.cvssV3Score !== 0) {
      writer.uint32(41).double(message.cvssV3Score);
    }
    for (const v of message.cwes) {
      writer.uint32(50).string(v!);
    }
    if (message.recommendation !== "") {
      writer.uint32(58).string(message.recommendation);
    }
    if (message.description !== "") {
      writer.uint32(66).string(message.description);
    }
    if (message.fixedVersion !== "") {
      writer.uint32(74).string(message.fixedVersion);
    }
    if (message.assessment !== undefined) {
      PolicyAssessmentResult.encode(message.assessment, writer.uint32(82).fork()).ldelim();
    }
    if (message.location !== "") {
      writer.uint32(90).string(message.location);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyVulnerabilityFinding {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyVulnerabilityFinding();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.message = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.externalId = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.packagePurl = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.severity = reader.string();
          continue;
        case 5:
          if (tag !== 41) {
            break;
          }

          message.cvssV3Score = reader.double();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.cwes.push(reader.string());
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.recommendation = reader.string();
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.description = reader.string();
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          message.fixedVersion = reader.string();
          continue;
        case 10:
          if (tag !== 82) {
            break;
          }

          message.assessment = PolicyAssessmentResult.decode(reader, reader.uint32());
          continue;
        case 11:
          if (tag !== 90) {
            break;
          }

          message.location = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyVulnerabilityFinding {
    return {
      message: isSet(object.message) ? String(object.message) : "",
      externalId: isSet(object.externalId) ? String(object.externalId) : "",
      packagePurl: isSet(object.packagePurl) ? String(object.packagePurl) : "",
      severity: isSet(object.severity) ? String(object.severity) : "",
      cvssV3Score: isSet(object.cvssV3Score) ? Number(object.cvssV3Score) : 0,
      cwes: Array.isArray(object?.cwes) ? object.cwes.map((e: any) => String(e)) : [],
      recommendation: isSet(object.recommendation) ? String(object.recommendation) : "",
      description: isSet(object.description) ? String(object.description) : "",
      fixedVersion: isSet(object.fixedVersion) ? String(object.fixedVersion) : "",
      assessment: isSet(object.assessment) ? PolicyAssessmentResult.fromJSON(object.assessment) : undefined,
      location: isSet(object.location) ? String(object.location) : "",
    };
  },

  toJSON(message: PolicyVulnerabilityFinding): unknown {
    const obj: any = {};
    message.message !== undefined && (obj.message = message.message);
    message.externalId !== undefined && (obj.externalId = message.externalId);
    message.packagePurl !== undefined && (obj.packagePurl = message.packagePurl);
    message.severity !== undefined && (obj.severity = message.severity);
    message.cvssV3Score !== undefined && (obj.cvssV3Score = message.cvssV3Score);
    if (message.cwes) {
      obj.cwes = message.cwes.map((e) => e);
    } else {
      obj.cwes = [];
    }
    message.recommendation !== undefined && (obj.recommendation = message.recommendation);
    message.description !== undefined && (obj.description = message.description);
    message.fixedVersion !== undefined && (obj.fixedVersion = message.fixedVersion);
    message.assessment !== undefined &&
      (obj.assessment = message.assessment ? PolicyAssessmentResult.toJSON(message.assessment) : undefined);
    message.location !== undefined && (obj.location = message.location);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyVulnerabilityFinding>, I>>(base?: I): PolicyVulnerabilityFinding {
    return PolicyVulnerabilityFinding.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyVulnerabilityFinding>, I>>(object: I): PolicyVulnerabilityFinding {
    const message = createBasePolicyVulnerabilityFinding();
    message.message = object.message ?? "";
    message.externalId = object.externalId ?? "";
    message.packagePurl = object.packagePurl ?? "";
    message.severity = object.severity ?? "";
    message.cvssV3Score = object.cvssV3Score ?? 0;
    message.cwes = object.cwes?.map((e) => e) || [];
    message.recommendation = object.recommendation ?? "";
    message.description = object.description ?? "";
    message.fixedVersion = object.fixedVersion ?? "";
    message.assessment = (object.assessment !== undefined && object.assessment !== null)
      ? PolicyAssessmentResult.fromPartial(object.assessment)
      : undefined;
    message.location = object.location ?? "";
    return message;
  },
};

function createBasePolicySASTFinding(): PolicySASTFinding {
  return {
    message: "",
    ruleId: "",
    severity: "",
    location: "",
    lineNumber: 0,
    codeSnippet: "",
    recommendation: "",
    severityScore: undefined,
    assessment: undefined,
  };
}

export const PolicySASTFinding = {
  encode(message: PolicySASTFinding, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.message !== "") {
      writer.uint32(10).string(message.message);
    }
    if (message.ruleId !== "") {
      writer.uint32(18).string(message.ruleId);
    }
    if (message.severity !== "") {
      writer.uint32(26).string(message.severity);
    }
    if (message.location !== "") {
      writer.uint32(34).string(message.location);
    }
    if (message.lineNumber !== 0) {
      writer.uint32(40).int32(message.lineNumber);
    }
    if (message.codeSnippet !== "") {
      writer.uint32(50).string(message.codeSnippet);
    }
    if (message.recommendation !== "") {
      writer.uint32(58).string(message.recommendation);
    }
    if (message.severityScore !== undefined) {
      writer.uint32(65).double(message.severityScore);
    }
    if (message.assessment !== undefined) {
      PolicyAssessmentResult.encode(message.assessment, writer.uint32(74).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicySASTFinding {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicySASTFinding();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.message = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.ruleId = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.severity = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.location = reader.string();
          continue;
        case 5:
          if (tag !== 40) {
            break;
          }

          message.lineNumber = reader.int32();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.codeSnippet = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.recommendation = reader.string();
          continue;
        case 8:
          if (tag !== 65) {
            break;
          }

          message.severityScore = reader.double();
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          message.assessment = PolicyAssessmentResult.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicySASTFinding {
    return {
      message: isSet(object.message) ? String(object.message) : "",
      ruleId: isSet(object.ruleId) ? String(object.ruleId) : "",
      severity: isSet(object.severity) ? String(object.severity) : "",
      location: isSet(object.location) ? String(object.location) : "",
      lineNumber: isSet(object.lineNumber) ? Number(object.lineNumber) : 0,
      codeSnippet: isSet(object.codeSnippet) ? String(object.codeSnippet) : "",
      recommendation: isSet(object.recommendation) ? String(object.recommendation) : "",
      severityScore: isSet(object.severityScore) ? Number(object.severityScore) : undefined,
      assessment: isSet(object.assessment) ? PolicyAssessmentResult.fromJSON(object.assessment) : undefined,
    };
  },

  toJSON(message: PolicySASTFinding): unknown {
    const obj: any = {};
    message.message !== undefined && (obj.message = message.message);
    message.ruleId !== undefined && (obj.ruleId = message.ruleId);
    message.severity !== undefined && (obj.severity = message.severity);
    message.location !== undefined && (obj.location = message.location);
    message.lineNumber !== undefined && (obj.lineNumber = Math.round(message.lineNumber));
    message.codeSnippet !== undefined && (obj.codeSnippet = message.codeSnippet);
    message.recommendation !== undefined && (obj.recommendation = message.recommendation);
    message.severityScore !== undefined && (obj.severityScore = message.severityScore);
    message.assessment !== undefined &&
      (obj.assessment = message.assessment ? PolicyAssessmentResult.toJSON(message.assessment) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicySASTFinding>, I>>(base?: I): PolicySASTFinding {
    return PolicySASTFinding.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicySASTFinding>, I>>(object: I): PolicySASTFinding {
    const message = createBasePolicySASTFinding();
    message.message = object.message ?? "";
    message.ruleId = object.ruleId ?? "";
    message.severity = object.severity ?? "";
    message.location = object.location ?? "";
    message.lineNumber = object.lineNumber ?? 0;
    message.codeSnippet = object.codeSnippet ?? "";
    message.recommendation = object.recommendation ?? "";
    message.severityScore = object.severityScore ?? undefined;
    message.assessment = (object.assessment !== undefined && object.assessment !== null)
      ? PolicyAssessmentResult.fromPartial(object.assessment)
      : undefined;
    return message;
  },
};

function createBasePolicyLicenseViolationFinding(): PolicyLicenseViolationFinding {
  return {
    message: "",
    componentName: "",
    packagePurl: "",
    licenseId: "",
    licenseName: "",
    componentVersion: "",
    recommendation: "",
    assessment: undefined,
  };
}

export const PolicyLicenseViolationFinding = {
  encode(message: PolicyLicenseViolationFinding, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.message !== "") {
      writer.uint32(10).string(message.message);
    }
    if (message.componentName !== "") {
      writer.uint32(18).string(message.componentName);
    }
    if (message.packagePurl !== "") {
      writer.uint32(26).string(message.packagePurl);
    }
    if (message.licenseId !== "") {
      writer.uint32(34).string(message.licenseId);
    }
    if (message.licenseName !== "") {
      writer.uint32(42).string(message.licenseName);
    }
    if (message.componentVersion !== "") {
      writer.uint32(50).string(message.componentVersion);
    }
    if (message.recommendation !== "") {
      writer.uint32(58).string(message.recommendation);
    }
    if (message.assessment !== undefined) {
      PolicyAssessmentResult.encode(message.assessment, writer.uint32(66).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyLicenseViolationFinding {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyLicenseViolationFinding();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.message = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.componentName = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.packagePurl = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.licenseId = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.licenseName = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.componentVersion = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.recommendation = reader.string();
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.assessment = PolicyAssessmentResult.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyLicenseViolationFinding {
    return {
      message: isSet(object.message) ? String(object.message) : "",
      componentName: isSet(object.componentName) ? String(object.componentName) : "",
      packagePurl: isSet(object.packagePurl) ? String(object.packagePurl) : "",
      licenseId: isSet(object.licenseId) ? String(object.licenseId) : "",
      licenseName: isSet(object.licenseName) ? String(object.licenseName) : "",
      componentVersion: isSet(object.componentVersion) ? String(object.componentVersion) : "",
      recommendation: isSet(object.recommendation) ? String(object.recommendation) : "",
      assessment: isSet(object.assessment) ? PolicyAssessmentResult.fromJSON(object.assessment) : undefined,
    };
  },

  toJSON(message: PolicyLicenseViolationFinding): unknown {
    const obj: any = {};
    message.message !== undefined && (obj.message = message.message);
    message.componentName !== undefined && (obj.componentName = message.componentName);
    message.packagePurl !== undefined && (obj.packagePurl = message.packagePurl);
    message.licenseId !== undefined && (obj.licenseId = message.licenseId);
    message.licenseName !== undefined && (obj.licenseName = message.licenseName);
    message.componentVersion !== undefined && (obj.componentVersion = message.componentVersion);
    message.recommendation !== undefined && (obj.recommendation = message.recommendation);
    message.assessment !== undefined &&
      (obj.assessment = message.assessment ? PolicyAssessmentResult.toJSON(message.assessment) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyLicenseViolationFinding>, I>>(base?: I): PolicyLicenseViolationFinding {
    return PolicyLicenseViolationFinding.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyLicenseViolationFinding>, I>>(
    object: I,
  ): PolicyLicenseViolationFinding {
    const message = createBasePolicyLicenseViolationFinding();
    message.message = object.message ?? "";
    message.componentName = object.componentName ?? "";
    message.packagePurl = object.packagePurl ?? "";
    message.licenseId = object.licenseId ?? "";
    message.licenseName = object.licenseName ?? "";
    message.componentVersion = object.componentVersion ?? "";
    message.recommendation = object.recommendation ?? "";
    message.assessment = (object.assessment !== undefined && object.assessment !== null)
      ? PolicyAssessmentResult.fromPartial(object.assessment)
      : undefined;
    return message;
  },
};

function createBasePolicyAssessmentResult(): PolicyAssessmentResult {
  return { effectiveStatus: "", assessments: [] };
}

export const PolicyAssessmentResult = {
  encode(message: PolicyAssessmentResult, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.effectiveStatus !== "") {
      writer.uint32(10).string(message.effectiveStatus);
    }
    for (const v of message.assessments) {
      PolicyAssessment.encode(v!, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyAssessmentResult {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyAssessmentResult();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.effectiveStatus = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.assessments.push(PolicyAssessment.decode(reader, reader.uint32()));
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyAssessmentResult {
    return {
      effectiveStatus: isSet(object.effectiveStatus) ? String(object.effectiveStatus) : "",
      assessments: Array.isArray(object?.assessments)
        ? object.assessments.map((e: any) => PolicyAssessment.fromJSON(e))
        : [],
    };
  },

  toJSON(message: PolicyAssessmentResult): unknown {
    const obj: any = {};
    message.effectiveStatus !== undefined && (obj.effectiveStatus = message.effectiveStatus);
    if (message.assessments) {
      obj.assessments = message.assessments.map((e) => e ? PolicyAssessment.toJSON(e) : undefined);
    } else {
      obj.assessments = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyAssessmentResult>, I>>(base?: I): PolicyAssessmentResult {
    return PolicyAssessmentResult.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyAssessmentResult>, I>>(object: I): PolicyAssessmentResult {
    const message = createBasePolicyAssessmentResult();
    message.effectiveStatus = object.effectiveStatus ?? "";
    message.assessments = object.assessments?.map((e) => PolicyAssessment.fromPartial(e)) || [];
    return message;
  },
};

function createBasePolicyAssessment(): PolicyAssessment {
  return { id: "", status: "", scope: "" };
}

export const PolicyAssessment = {
  encode(message: PolicyAssessment, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== "") {
      writer.uint32(10).string(message.id);
    }
    if (message.status !== "") {
      writer.uint32(18).string(message.status);
    }
    if (message.scope !== "") {
      writer.uint32(26).string(message.scope);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): PolicyAssessment {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBasePolicyAssessment();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.id = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.status = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.scope = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): PolicyAssessment {
    return {
      id: isSet(object.id) ? String(object.id) : "",
      status: isSet(object.status) ? String(object.status) : "",
      scope: isSet(object.scope) ? String(object.scope) : "",
    };
  },

  toJSON(message: PolicyAssessment): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.status !== undefined && (obj.status = message.status);
    message.scope !== undefined && (obj.scope = message.scope);
    return obj;
  },

  create<I extends Exact<DeepPartial<PolicyAssessment>, I>>(base?: I): PolicyAssessment {
    return PolicyAssessment.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<PolicyAssessment>, I>>(object: I): PolicyAssessment {
    const message = createBasePolicyAssessment();
    message.id = object.id ?? "";
    message.status = object.status ?? "";
    message.scope = object.scope ?? "";
    return message;
  },
};

function createBaseCommit(): Commit {
  return {
    hash: "",
    authorEmail: "",
    authorName: "",
    message: "",
    date: undefined,
    remotes: [],
    signature: "",
    platformVerification: undefined,
  };
}

export const Commit = {
  encode(message: Commit, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.hash !== "") {
      writer.uint32(10).string(message.hash);
    }
    if (message.authorEmail !== "") {
      writer.uint32(18).string(message.authorEmail);
    }
    if (message.authorName !== "") {
      writer.uint32(26).string(message.authorName);
    }
    if (message.message !== "") {
      writer.uint32(34).string(message.message);
    }
    if (message.date !== undefined) {
      Timestamp.encode(toTimestamp(message.date), writer.uint32(42).fork()).ldelim();
    }
    for (const v of message.remotes) {
      Commit_Remote.encode(v!, writer.uint32(50).fork()).ldelim();
    }
    if (message.signature !== "") {
      writer.uint32(58).string(message.signature);
    }
    if (message.platformVerification !== undefined) {
      Commit_CommitVerification.encode(message.platformVerification, writer.uint32(66).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Commit {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseCommit();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.hash = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.authorEmail = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.authorName = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.message = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.date = fromTimestamp(Timestamp.decode(reader, reader.uint32()));
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.remotes.push(Commit_Remote.decode(reader, reader.uint32()));
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.signature = reader.string();
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.platformVerification = Commit_CommitVerification.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Commit {
    return {
      hash: isSet(object.hash) ? String(object.hash) : "",
      authorEmail: isSet(object.authorEmail) ? String(object.authorEmail) : "",
      authorName: isSet(object.authorName) ? String(object.authorName) : "",
      message: isSet(object.message) ? String(object.message) : "",
      date: isSet(object.date) ? fromJsonTimestamp(object.date) : undefined,
      remotes: Array.isArray(object?.remotes) ? object.remotes.map((e: any) => Commit_Remote.fromJSON(e)) : [],
      signature: isSet(object.signature) ? String(object.signature) : "",
      platformVerification: isSet(object.platformVerification)
        ? Commit_CommitVerification.fromJSON(object.platformVerification)
        : undefined,
    };
  },

  toJSON(message: Commit): unknown {
    const obj: any = {};
    message.hash !== undefined && (obj.hash = message.hash);
    message.authorEmail !== undefined && (obj.authorEmail = message.authorEmail);
    message.authorName !== undefined && (obj.authorName = message.authorName);
    message.message !== undefined && (obj.message = message.message);
    message.date !== undefined && (obj.date = message.date.toISOString());
    if (message.remotes) {
      obj.remotes = message.remotes.map((e) => e ? Commit_Remote.toJSON(e) : undefined);
    } else {
      obj.remotes = [];
    }
    message.signature !== undefined && (obj.signature = message.signature);
    message.platformVerification !== undefined && (obj.platformVerification = message.platformVerification
      ? Commit_CommitVerification.toJSON(message.platformVerification)
      : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<Commit>, I>>(base?: I): Commit {
    return Commit.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Commit>, I>>(object: I): Commit {
    const message = createBaseCommit();
    message.hash = object.hash ?? "";
    message.authorEmail = object.authorEmail ?? "";
    message.authorName = object.authorName ?? "";
    message.message = object.message ?? "";
    message.date = object.date ?? undefined;
    message.remotes = object.remotes?.map((e) => Commit_Remote.fromPartial(e)) || [];
    message.signature = object.signature ?? "";
    message.platformVerification = (object.platformVerification !== undefined && object.platformVerification !== null)
      ? Commit_CommitVerification.fromPartial(object.platformVerification)
      : undefined;
    return message;
  },
};

function createBaseCommit_Remote(): Commit_Remote {
  return { name: "", url: "" };
}

export const Commit_Remote = {
  encode(message: Commit_Remote, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.url !== "") {
      writer.uint32(18).string(message.url);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Commit_Remote {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseCommit_Remote();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.name = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.url = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Commit_Remote {
    return { name: isSet(object.name) ? String(object.name) : "", url: isSet(object.url) ? String(object.url) : "" };
  },

  toJSON(message: Commit_Remote): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.url !== undefined && (obj.url = message.url);
    return obj;
  },

  create<I extends Exact<DeepPartial<Commit_Remote>, I>>(base?: I): Commit_Remote {
    return Commit_Remote.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Commit_Remote>, I>>(object: I): Commit_Remote {
    const message = createBaseCommit_Remote();
    message.name = object.name ?? "";
    message.url = object.url ?? "";
    return message;
  },
};

function createBaseCommit_CommitVerification(): Commit_CommitVerification {
  return { attempted: false, status: 0, reason: "", platform: "", keyId: "", signatureAlgorithm: "" };
}

export const Commit_CommitVerification = {
  encode(message: Commit_CommitVerification, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.attempted === true) {
      writer.uint32(8).bool(message.attempted);
    }
    if (message.status !== 0) {
      writer.uint32(16).int32(message.status);
    }
    if (message.reason !== "") {
      writer.uint32(26).string(message.reason);
    }
    if (message.platform !== "") {
      writer.uint32(34).string(message.platform);
    }
    if (message.keyId !== "") {
      writer.uint32(42).string(message.keyId);
    }
    if (message.signatureAlgorithm !== "") {
      writer.uint32(50).string(message.signatureAlgorithm);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): Commit_CommitVerification {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseCommit_CommitVerification();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.attempted = reader.bool();
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.status = reader.int32() as any;
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.reason = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.platform = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.keyId = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.signatureAlgorithm = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): Commit_CommitVerification {
    return {
      attempted: isSet(object.attempted) ? Boolean(object.attempted) : false,
      status: isSet(object.status) ? commit_CommitVerification_VerificationStatusFromJSON(object.status) : 0,
      reason: isSet(object.reason) ? String(object.reason) : "",
      platform: isSet(object.platform) ? String(object.platform) : "",
      keyId: isSet(object.keyId) ? String(object.keyId) : "",
      signatureAlgorithm: isSet(object.signatureAlgorithm) ? String(object.signatureAlgorithm) : "",
    };
  },

  toJSON(message: Commit_CommitVerification): unknown {
    const obj: any = {};
    message.attempted !== undefined && (obj.attempted = message.attempted);
    message.status !== undefined && (obj.status = commit_CommitVerification_VerificationStatusToJSON(message.status));
    message.reason !== undefined && (obj.reason = message.reason);
    message.platform !== undefined && (obj.platform = message.platform);
    message.keyId !== undefined && (obj.keyId = message.keyId);
    message.signatureAlgorithm !== undefined && (obj.signatureAlgorithm = message.signatureAlgorithm);
    return obj;
  },

  create<I extends Exact<DeepPartial<Commit_CommitVerification>, I>>(base?: I): Commit_CommitVerification {
    return Commit_CommitVerification.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<Commit_CommitVerification>, I>>(object: I): Commit_CommitVerification {
    const message = createBaseCommit_CommitVerification();
    message.attempted = object.attempted ?? false;
    message.status = object.status ?? 0;
    message.reason = object.reason ?? "";
    message.platform = object.platform ?? "";
    message.keyId = object.keyId ?? "";
    message.signatureAlgorithm = object.signatureAlgorithm ?? "";
    return message;
  },
};

function createBaseCraftingState(): CraftingState {
  return { inputSchema: undefined, schemaV2: undefined, attestation: undefined, dryRun: false, uiDashboardUrl: "" };
}

export const CraftingState = {
  encode(message: CraftingState, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.inputSchema !== undefined) {
      CraftingSchema.encode(message.inputSchema, writer.uint32(10).fork()).ldelim();
    }
    if (message.schemaV2 !== undefined) {
      CraftingSchemaV2.encode(message.schemaV2, writer.uint32(34).fork()).ldelim();
    }
    if (message.attestation !== undefined) {
      Attestation.encode(message.attestation, writer.uint32(18).fork()).ldelim();
    }
    if (message.dryRun === true) {
      writer.uint32(24).bool(message.dryRun);
    }
    if (message.uiDashboardUrl !== "") {
      writer.uint32(42).string(message.uiDashboardUrl);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): CraftingState {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseCraftingState();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.inputSchema = CraftingSchema.decode(reader, reader.uint32());
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.schemaV2 = CraftingSchemaV2.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.attestation = Attestation.decode(reader, reader.uint32());
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.dryRun = reader.bool();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.uiDashboardUrl = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): CraftingState {
    return {
      inputSchema: isSet(object.inputSchema) ? CraftingSchema.fromJSON(object.inputSchema) : undefined,
      schemaV2: isSet(object.schemaV2) ? CraftingSchemaV2.fromJSON(object.schemaV2) : undefined,
      attestation: isSet(object.attestation) ? Attestation.fromJSON(object.attestation) : undefined,
      dryRun: isSet(object.dryRun) ? Boolean(object.dryRun) : false,
      uiDashboardUrl: isSet(object.uiDashboardUrl) ? String(object.uiDashboardUrl) : "",
    };
  },

  toJSON(message: CraftingState): unknown {
    const obj: any = {};
    message.inputSchema !== undefined &&
      (obj.inputSchema = message.inputSchema ? CraftingSchema.toJSON(message.inputSchema) : undefined);
    message.schemaV2 !== undefined &&
      (obj.schemaV2 = message.schemaV2 ? CraftingSchemaV2.toJSON(message.schemaV2) : undefined);
    message.attestation !== undefined &&
      (obj.attestation = message.attestation ? Attestation.toJSON(message.attestation) : undefined);
    message.dryRun !== undefined && (obj.dryRun = message.dryRun);
    message.uiDashboardUrl !== undefined && (obj.uiDashboardUrl = message.uiDashboardUrl);
    return obj;
  },

  create<I extends Exact<DeepPartial<CraftingState>, I>>(base?: I): CraftingState {
    return CraftingState.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<CraftingState>, I>>(object: I): CraftingState {
    const message = createBaseCraftingState();
    message.inputSchema = (object.inputSchema !== undefined && object.inputSchema !== null)
      ? CraftingSchema.fromPartial(object.inputSchema)
      : undefined;
    message.schemaV2 = (object.schemaV2 !== undefined && object.schemaV2 !== null)
      ? CraftingSchemaV2.fromPartial(object.schemaV2)
      : undefined;
    message.attestation = (object.attestation !== undefined && object.attestation !== null)
      ? Attestation.fromPartial(object.attestation)
      : undefined;
    message.dryRun = object.dryRun ?? false;
    message.uiDashboardUrl = object.uiDashboardUrl ?? "";
    return message;
  },
};

function createBaseWorkflowMetadata(): WorkflowMetadata {
  return {
    name: "",
    project: "",
    projectVersion: "",
    version: undefined,
    team: "",
    workflowId: "",
    workflowRunId: "",
    schemaRevision: "",
    contractName: "",
    organization: "",
  };
}

export const WorkflowMetadata = {
  encode(message: WorkflowMetadata, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.project !== "") {
      writer.uint32(18).string(message.project);
    }
    if (message.projectVersion !== "") {
      writer.uint32(74).string(message.projectVersion);
    }
    if (message.version !== undefined) {
      ProjectVersion.encode(message.version, writer.uint32(82).fork()).ldelim();
    }
    if (message.team !== "") {
      writer.uint32(26).string(message.team);
    }
    if (message.workflowId !== "") {
      writer.uint32(42).string(message.workflowId);
    }
    if (message.workflowRunId !== "") {
      writer.uint32(50).string(message.workflowRunId);
    }
    if (message.schemaRevision !== "") {
      writer.uint32(58).string(message.schemaRevision);
    }
    if (message.contractName !== "") {
      writer.uint32(90).string(message.contractName);
    }
    if (message.organization !== "") {
      writer.uint32(66).string(message.organization);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowMetadata {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowMetadata();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.name = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.project = reader.string();
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          message.projectVersion = reader.string();
          continue;
        case 10:
          if (tag !== 82) {
            break;
          }

          message.version = ProjectVersion.decode(reader, reader.uint32());
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.team = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.workflowId = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.workflowRunId = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.schemaRevision = reader.string();
          continue;
        case 11:
          if (tag !== 90) {
            break;
          }

          message.contractName = reader.string();
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.organization = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowMetadata {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      project: isSet(object.project) ? String(object.project) : "",
      projectVersion: isSet(object.projectVersion) ? String(object.projectVersion) : "",
      version: isSet(object.version) ? ProjectVersion.fromJSON(object.version) : undefined,
      team: isSet(object.team) ? String(object.team) : "",
      workflowId: isSet(object.workflowId) ? String(object.workflowId) : "",
      workflowRunId: isSet(object.workflowRunId) ? String(object.workflowRunId) : "",
      schemaRevision: isSet(object.schemaRevision) ? String(object.schemaRevision) : "",
      contractName: isSet(object.contractName) ? String(object.contractName) : "",
      organization: isSet(object.organization) ? String(object.organization) : "",
    };
  },

  toJSON(message: WorkflowMetadata): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.project !== undefined && (obj.project = message.project);
    message.projectVersion !== undefined && (obj.projectVersion = message.projectVersion);
    message.version !== undefined &&
      (obj.version = message.version ? ProjectVersion.toJSON(message.version) : undefined);
    message.team !== undefined && (obj.team = message.team);
    message.workflowId !== undefined && (obj.workflowId = message.workflowId);
    message.workflowRunId !== undefined && (obj.workflowRunId = message.workflowRunId);
    message.schemaRevision !== undefined && (obj.schemaRevision = message.schemaRevision);
    message.contractName !== undefined && (obj.contractName = message.contractName);
    message.organization !== undefined && (obj.organization = message.organization);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowMetadata>, I>>(base?: I): WorkflowMetadata {
    return WorkflowMetadata.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowMetadata>, I>>(object: I): WorkflowMetadata {
    const message = createBaseWorkflowMetadata();
    message.name = object.name ?? "";
    message.project = object.project ?? "";
    message.projectVersion = object.projectVersion ?? "";
    message.version = (object.version !== undefined && object.version !== null)
      ? ProjectVersion.fromPartial(object.version)
      : undefined;
    message.team = object.team ?? "";
    message.workflowId = object.workflowId ?? "";
    message.workflowRunId = object.workflowRunId ?? "";
    message.schemaRevision = object.schemaRevision ?? "";
    message.contractName = object.contractName ?? "";
    message.organization = object.organization ?? "";
    return message;
  },
};

function createBaseProjectVersion(): ProjectVersion {
  return { version: "", prerelease: false, markAsReleased: false };
}

export const ProjectVersion = {
  encode(message: ProjectVersion, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.version !== "") {
      writer.uint32(10).string(message.version);
    }
    if (message.prerelease === true) {
      writer.uint32(16).bool(message.prerelease);
    }
    if (message.markAsReleased === true) {
      writer.uint32(24).bool(message.markAsReleased);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): ProjectVersion {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseProjectVersion();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.version = reader.string();
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.prerelease = reader.bool();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.markAsReleased = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): ProjectVersion {
    return {
      version: isSet(object.version) ? String(object.version) : "",
      prerelease: isSet(object.prerelease) ? Boolean(object.prerelease) : false,
      markAsReleased: isSet(object.markAsReleased) ? Boolean(object.markAsReleased) : false,
    };
  },

  toJSON(message: ProjectVersion): unknown {
    const obj: any = {};
    message.version !== undefined && (obj.version = message.version);
    message.prerelease !== undefined && (obj.prerelease = message.prerelease);
    message.markAsReleased !== undefined && (obj.markAsReleased = message.markAsReleased);
    return obj;
  },

  create<I extends Exact<DeepPartial<ProjectVersion>, I>>(base?: I): ProjectVersion {
    return ProjectVersion.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<ProjectVersion>, I>>(object: I): ProjectVersion {
    const message = createBaseProjectVersion();
    message.version = object.version ?? "";
    message.prerelease = object.prerelease ?? false;
    message.markAsReleased = object.markAsReleased ?? false;
    return message;
  },
};

function createBaseResourceDescriptor(): ResourceDescriptor {
  return {
    name: "",
    uri: "",
    digest: {},
    content: new Uint8Array(0),
    downloadLocation: "",
    mediaType: "",
    annotations: undefined,
  };
}

export const ResourceDescriptor = {
  encode(message: ResourceDescriptor, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.uri !== "") {
      writer.uint32(18).string(message.uri);
    }
    Object.entries(message.digest).forEach(([key, value]) => {
      ResourceDescriptor_DigestEntry.encode({ key: key as any, value }, writer.uint32(26).fork()).ldelim();
    });
    if (message.content.length !== 0) {
      writer.uint32(34).bytes(message.content);
    }
    if (message.downloadLocation !== "") {
      writer.uint32(42).string(message.downloadLocation);
    }
    if (message.mediaType !== "") {
      writer.uint32(50).string(message.mediaType);
    }
    if (message.annotations !== undefined) {
      Struct.encode(Struct.wrap(message.annotations), writer.uint32(58).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): ResourceDescriptor {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseResourceDescriptor();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.name = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.uri = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          const entry3 = ResourceDescriptor_DigestEntry.decode(reader, reader.uint32());
          if (entry3.value !== undefined) {
            message.digest[entry3.key] = entry3.value;
          }
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.content = reader.bytes();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.downloadLocation = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.mediaType = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.annotations = Struct.unwrap(Struct.decode(reader, reader.uint32()));
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): ResourceDescriptor {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      uri: isSet(object.uri) ? String(object.uri) : "",
      digest: isObject(object.digest)
        ? Object.entries(object.digest).reduce<{ [key: string]: string }>((acc, [key, value]) => {
          acc[key] = String(value);
          return acc;
        }, {})
        : {},
      content: isSet(object.content) ? bytesFromBase64(object.content) : new Uint8Array(0),
      downloadLocation: isSet(object.downloadLocation) ? String(object.downloadLocation) : "",
      mediaType: isSet(object.mediaType) ? String(object.mediaType) : "",
      annotations: isObject(object.annotations) ? object.annotations : undefined,
    };
  },

  toJSON(message: ResourceDescriptor): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.uri !== undefined && (obj.uri = message.uri);
    obj.digest = {};
    if (message.digest) {
      Object.entries(message.digest).forEach(([k, v]) => {
        obj.digest[k] = v;
      });
    }
    message.content !== undefined &&
      (obj.content = base64FromBytes(message.content !== undefined ? message.content : new Uint8Array(0)));
    message.downloadLocation !== undefined && (obj.downloadLocation = message.downloadLocation);
    message.mediaType !== undefined && (obj.mediaType = message.mediaType);
    message.annotations !== undefined && (obj.annotations = message.annotations);
    return obj;
  },

  create<I extends Exact<DeepPartial<ResourceDescriptor>, I>>(base?: I): ResourceDescriptor {
    return ResourceDescriptor.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<ResourceDescriptor>, I>>(object: I): ResourceDescriptor {
    const message = createBaseResourceDescriptor();
    message.name = object.name ?? "";
    message.uri = object.uri ?? "";
    message.digest = Object.entries(object.digest ?? {}).reduce<{ [key: string]: string }>((acc, [key, value]) => {
      if (value !== undefined) {
        acc[key] = String(value);
      }
      return acc;
    }, {});
    message.content = object.content ?? new Uint8Array(0);
    message.downloadLocation = object.downloadLocation ?? "";
    message.mediaType = object.mediaType ?? "";
    message.annotations = object.annotations ?? undefined;
    return message;
  },
};

function createBaseResourceDescriptor_DigestEntry(): ResourceDescriptor_DigestEntry {
  return { key: "", value: "" };
}

export const ResourceDescriptor_DigestEntry = {
  encode(message: ResourceDescriptor_DigestEntry, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.key !== "") {
      writer.uint32(10).string(message.key);
    }
    if (message.value !== "") {
      writer.uint32(18).string(message.value);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): ResourceDescriptor_DigestEntry {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseResourceDescriptor_DigestEntry();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.key = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.value = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): ResourceDescriptor_DigestEntry {
    return { key: isSet(object.key) ? String(object.key) : "", value: isSet(object.value) ? String(object.value) : "" };
  },

  toJSON(message: ResourceDescriptor_DigestEntry): unknown {
    const obj: any = {};
    message.key !== undefined && (obj.key = message.key);
    message.value !== undefined && (obj.value = message.value);
    return obj;
  },

  create<I extends Exact<DeepPartial<ResourceDescriptor_DigestEntry>, I>>(base?: I): ResourceDescriptor_DigestEntry {
    return ResourceDescriptor_DigestEntry.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<ResourceDescriptor_DigestEntry>, I>>(
    object: I,
  ): ResourceDescriptor_DigestEntry {
    const message = createBaseResourceDescriptor_DigestEntry();
    message.key = object.key ?? "";
    message.value = object.value ?? "";
    return message;
  },
};

declare var self: any | undefined;
declare var window: any | undefined;
declare var global: any | undefined;
var tsProtoGlobalThis: any = (() => {
  if (typeof globalThis !== "undefined") {
    return globalThis;
  }
  if (typeof self !== "undefined") {
    return self;
  }
  if (typeof window !== "undefined") {
    return window;
  }
  if (typeof global !== "undefined") {
    return global;
  }
  throw "Unable to locate global object";
})();

function bytesFromBase64(b64: string): Uint8Array {
  if (tsProtoGlobalThis.Buffer) {
    return Uint8Array.from(tsProtoGlobalThis.Buffer.from(b64, "base64"));
  } else {
    const bin = tsProtoGlobalThis.atob(b64);
    const arr = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; ++i) {
      arr[i] = bin.charCodeAt(i);
    }
    return arr;
  }
}

function base64FromBytes(arr: Uint8Array): string {
  if (tsProtoGlobalThis.Buffer) {
    return tsProtoGlobalThis.Buffer.from(arr).toString("base64");
  } else {
    const bin: string[] = [];
    arr.forEach((byte) => {
      bin.push(String.fromCharCode(byte));
    });
    return tsProtoGlobalThis.btoa(bin.join(""));
  }
}

type Builtin = Date | Function | Uint8Array | string | number | boolean | undefined;

export type DeepPartial<T> = T extends Builtin ? T
  : T extends Array<infer U> ? Array<DeepPartial<U>> : T extends ReadonlyArray<infer U> ? ReadonlyArray<DeepPartial<U>>
  : T extends {} ? { [K in keyof T]?: DeepPartial<T[K]> }
  : Partial<T>;

type KeysOfUnion<T> = T extends T ? keyof T : never;
export type Exact<P, I extends P> = P extends Builtin ? P
  : P & { [K in keyof P]: Exact<P[K], I[K]> } & { [K in Exclude<keyof I, KeysOfUnion<P>>]: never };

function toTimestamp(date: Date): Timestamp {
  const seconds = date.getTime() / 1_000;
  const nanos = (date.getTime() % 1_000) * 1_000_000;
  return { seconds, nanos };
}

function fromTimestamp(t: Timestamp): Date {
  let millis = (t.seconds || 0) * 1_000;
  millis += (t.nanos || 0) / 1_000_000;
  return new Date(millis);
}

function fromJsonTimestamp(o: any): Date {
  if (o instanceof Date) {
    return o;
  } else if (typeof o === "string") {
    return new Date(o);
  } else {
    return fromTimestamp(Timestamp.fromJSON(o));
  }
}

function isObject(value: any): boolean {
  return typeof value === "object" && value !== null;
}

function isSet(value: any): boolean {
  return value !== null && value !== undefined;
}
