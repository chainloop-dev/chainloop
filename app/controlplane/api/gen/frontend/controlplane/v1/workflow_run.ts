/* eslint-disable */
import { grpc } from "@improbable-eng/grpc-web";
import { BrowserHeaders } from "browser-headers";
import Long from "long";
import _m0 from "protobufjs/minimal";
import { Timestamp } from "../../google/protobuf/timestamp";
import {
  CraftingSchema_Runner_RunnerType,
  craftingSchema_Runner_RunnerTypeFromJSON,
  craftingSchema_Runner_RunnerTypeToJSON,
  Policy,
  PolicyGroup,
} from "../../workflowcontract/v1/crafting_schema";
import { CursorPaginationRequest, CursorPaginationResponse } from "./pagination";
import {
  AttestationItem,
  CASBackendItem,
  PolicyGatesFilter,
  policyGatesFilterFromJSON,
  policyGatesFilterToJSON,
  PolicyStatusFilter,
  policyStatusFilterFromJSON,
  policyStatusFilterToJSON,
  PolicyViolationsFilter,
  policyViolationsFilterFromJSON,
  policyViolationsFilterToJSON,
  RunStatus,
  runStatusFromJSON,
  runStatusToJSON,
  WorkflowContractVersionItem,
  WorkflowItem,
  WorkflowRunItem,
} from "./response_messages";

export const protobufPackage = "controlplane.v1";

export interface FindOrCreateWorkflowRequest {
  workflowName: string;
  projectName: string;
  /** name of an existing contract */
  contractName: string;
  /** raw contract bytes that can be used to create or update the contract */
  contractBytes: Uint8Array;
}

export interface FindOrCreateWorkflowResponse {
  result?: WorkflowItem;
}

export interface AttestationServiceGetPolicyRequest {
  /** Provider name. If not set, the default provider will be used */
  provider: string;
  /** Policy name (it must exist in the provider) */
  policyName: string;
  /** The org owning this policy */
  orgName: string;
}

export interface AttestationServiceGetPolicyResponse {
  policy?: Policy;
  /** FQDN of the policy in the provider */
  reference?: RemotePolicyReference;
}

export interface RemotePolicyReference {
  url: string;
  digest: string;
}

export interface AttestationServiceGetPolicyGroupRequest {
  /** Provider name. If not set, the default provider will be used */
  provider: string;
  /** Group name (it must exist in the provider) */
  groupName: string;
  /** The org owning this group */
  orgName: string;
}

export interface AttestationServiceGetPolicyGroupResponse {
  group?: PolicyGroup;
  /** FQDN of the policy in the provider */
  reference?: RemotePolicyReference;
}

export interface AttestationServiceGetContractRequest {
  contractRevision: number;
  workflowName: string;
  projectName: string;
}

export interface AttestationServiceGetContractResponse {
  result?: AttestationServiceGetContractResponse_Result;
}

export interface AttestationServiceGetContractResponse_Result {
  workflow?: WorkflowItem;
  contract?: WorkflowContractVersionItem;
}

export interface AttestationServiceInitRequest {
  contractRevision: number;
  jobUrl: string;
  runner: CraftingSchema_Runner_RunnerType;
  workflowName: string;
  projectName: string;
  /** Optional project version */
  projectVersion: string;
  /** Optional flag to require that the project version already exists */
  requireExistingVersion: boolean;
  /**
   * Use the latest project version instead of specifying one explicitly.
   * Mutually exclusive with project_version.
   */
  useLatestVersion: boolean;
  /**
   * Optional flag to control whether the version should be marked as the latest.
   * Omitted: default behavior (new versions become latest).
   * true: force promote to latest (only pre-release versions).
   * false: skip latest promotion.
   * Mutually exclusive with use_latest_version.
   */
  markAsLatest?: boolean | undefined;
}

export interface AttestationServiceInitResponse {
  result?: AttestationServiceInitResponse_Result;
}

export interface AttestationServiceInitResponse_Result {
  workflowRun?: WorkflowRunItem;
  /** organization name */
  organization: string;
  /** fail the attestation if there is a violation in any policy */
  blockOnPolicyViolation: boolean;
  /** Signing options */
  signingOptions?: AttestationServiceInitResponse_SigningOptions;
  /** array of hostnames that are allowed to be used in the policies */
  policiesAllowedHostnames: string[];
  /** URL pointing to the web dashboard. It might be empty if not available */
  uiDashboardUrl: string;
  /** Whether AI agent config collection is enabled at the org level */
  enableAiAgentCollector: boolean;
  /** Whether to skip storing the environment variables automatically discovered by the CI runner in the attestation */
  skipRunnerEnvVars: boolean;
  /**
   * Names of the environment variables whose values the CLI replaces with "[REDACTED]".
   * The control plane resolves them from the org setting and enforces the same list at push.
   */
  redactedEnvVars: string[];
}

export interface AttestationServiceInitResponse_SigningOptions {
  /** TSA service to be used for signing */
  timestampAuthorityUrl: string;
  /** If set, the attestation wil be signed with ephemeral certificates issued by this CA */
  signingCa: string;
}

export interface AttestationServiceStoreRequest {
  /** encoded Sigstore attestation bundle */
  attestationBundle: Uint8Array;
  workflowRunId: string;
  /** mark the associated version as released */
  markVersionAsReleased?: boolean | undefined;
}

export interface AttestationServiceStoreResponse {
  result?: AttestationServiceStoreResponse_Result;
}

export interface AttestationServiceStoreResponse_Result {
  /** attestation digest */
  digest: string;
}

export interface AttestationServiceCancelRequest {
  workflowRunId: string;
  trigger: AttestationServiceCancelRequest_TriggerType;
  reason: string;
}

export enum AttestationServiceCancelRequest_TriggerType {
  TRIGGER_TYPE_UNSPECIFIED = 0,
  TRIGGER_TYPE_FAILURE = 1,
  TRIGGER_TYPE_CANCELLATION = 2,
  UNRECOGNIZED = -1,
}

export function attestationServiceCancelRequest_TriggerTypeFromJSON(
  object: any,
): AttestationServiceCancelRequest_TriggerType {
  switch (object) {
    case 0:
    case "TRIGGER_TYPE_UNSPECIFIED":
      return AttestationServiceCancelRequest_TriggerType.TRIGGER_TYPE_UNSPECIFIED;
    case 1:
    case "TRIGGER_TYPE_FAILURE":
      return AttestationServiceCancelRequest_TriggerType.TRIGGER_TYPE_FAILURE;
    case 2:
    case "TRIGGER_TYPE_CANCELLATION":
      return AttestationServiceCancelRequest_TriggerType.TRIGGER_TYPE_CANCELLATION;
    case -1:
    case "UNRECOGNIZED":
    default:
      return AttestationServiceCancelRequest_TriggerType.UNRECOGNIZED;
  }
}

export function attestationServiceCancelRequest_TriggerTypeToJSON(
  object: AttestationServiceCancelRequest_TriggerType,
): string {
  switch (object) {
    case AttestationServiceCancelRequest_TriggerType.TRIGGER_TYPE_UNSPECIFIED:
      return "TRIGGER_TYPE_UNSPECIFIED";
    case AttestationServiceCancelRequest_TriggerType.TRIGGER_TYPE_FAILURE:
      return "TRIGGER_TYPE_FAILURE";
    case AttestationServiceCancelRequest_TriggerType.TRIGGER_TYPE_CANCELLATION:
      return "TRIGGER_TYPE_CANCELLATION";
    case AttestationServiceCancelRequest_TriggerType.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export interface AttestationServiceCancelResponse {
}

export interface AttestationServiceRecordEventRequest {
  workflowRunId: string;
  /** id, created_at, and source are set by the server and ignored here. */
  event?: WorkflowRunEvent;
}

export interface AttestationServiceRecordEventResponse {
}

/**
 * A progress event of a workflow run. Unsigned and informational only.
 * It is never part of the attestation.
 */
export interface WorkflowRunEvent {
  id: string;
  /** Time the control plane received the event */
  createdAt?: Date;
  source: WorkflowRunEvent_Source;
  type: WorkflowRunEvent_Type;
  /** Events with the same key are one step of the timeline */
  key: string;
  status: WorkflowRunEvent_Status;
  message: string;
  attestation?: WorkflowRunEvent_AttestationAttributes | undefined;
  material?: WorkflowRunEvent_MaterialAttributes | undefined;
  custom?: WorkflowRunEvent_CustomAttributes | undefined;
}

export enum WorkflowRunEvent_Source {
  SOURCE_UNSPECIFIED = 0,
  SOURCE_CLI = 1,
  SOURCE_CONTROL_PLANE = 2,
  UNRECOGNIZED = -1,
}

export function workflowRunEvent_SourceFromJSON(object: any): WorkflowRunEvent_Source {
  switch (object) {
    case 0:
    case "SOURCE_UNSPECIFIED":
      return WorkflowRunEvent_Source.SOURCE_UNSPECIFIED;
    case 1:
    case "SOURCE_CLI":
      return WorkflowRunEvent_Source.SOURCE_CLI;
    case 2:
    case "SOURCE_CONTROL_PLANE":
      return WorkflowRunEvent_Source.SOURCE_CONTROL_PLANE;
    case -1:
    case "UNRECOGNIZED":
    default:
      return WorkflowRunEvent_Source.UNRECOGNIZED;
  }
}

export function workflowRunEvent_SourceToJSON(object: WorkflowRunEvent_Source): string {
  switch (object) {
    case WorkflowRunEvent_Source.SOURCE_UNSPECIFIED:
      return "SOURCE_UNSPECIFIED";
    case WorkflowRunEvent_Source.SOURCE_CLI:
      return "SOURCE_CLI";
    case WorkflowRunEvent_Source.SOURCE_CONTROL_PLANE:
      return "SOURCE_CONTROL_PLANE";
    case WorkflowRunEvent_Source.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export enum WorkflowRunEvent_Type {
  TYPE_UNSPECIFIED = 0,
  TYPE_ATTESTATION = 1,
  TYPE_MATERIAL = 2,
  /**
   * TYPE_CUSTOM - A step that the pipeline records with chainloop attestation event. Its only attributes are
   * CustomAttributes, and its key has the format of an annotation name, up to 64 characters.
   */
  TYPE_CUSTOM = 4,
  UNRECOGNIZED = -1,
}

export function workflowRunEvent_TypeFromJSON(object: any): WorkflowRunEvent_Type {
  switch (object) {
    case 0:
    case "TYPE_UNSPECIFIED":
      return WorkflowRunEvent_Type.TYPE_UNSPECIFIED;
    case 1:
    case "TYPE_ATTESTATION":
      return WorkflowRunEvent_Type.TYPE_ATTESTATION;
    case 2:
    case "TYPE_MATERIAL":
      return WorkflowRunEvent_Type.TYPE_MATERIAL;
    case 4:
    case "TYPE_CUSTOM":
      return WorkflowRunEvent_Type.TYPE_CUSTOM;
    case -1:
    case "UNRECOGNIZED":
    default:
      return WorkflowRunEvent_Type.UNRECOGNIZED;
  }
}

export function workflowRunEvent_TypeToJSON(object: WorkflowRunEvent_Type): string {
  switch (object) {
    case WorkflowRunEvent_Type.TYPE_UNSPECIFIED:
      return "TYPE_UNSPECIFIED";
    case WorkflowRunEvent_Type.TYPE_ATTESTATION:
      return "TYPE_ATTESTATION";
    case WorkflowRunEvent_Type.TYPE_MATERIAL:
      return "TYPE_MATERIAL";
    case WorkflowRunEvent_Type.TYPE_CUSTOM:
      return "TYPE_CUSTOM";
    case WorkflowRunEvent_Type.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export enum WorkflowRunEvent_Status {
  STATUS_UNSPECIFIED = 0,
  STATUS_STARTED = 1,
  STATUS_SUCCEEDED = 2,
  STATUS_FAILED = 3,
  STATUS_CANCELED = 4,
  /** STATUS_SKIPPED - The step did not run. Only custom events accept it. */
  STATUS_SKIPPED = 5,
  UNRECOGNIZED = -1,
}

export function workflowRunEvent_StatusFromJSON(object: any): WorkflowRunEvent_Status {
  switch (object) {
    case 0:
    case "STATUS_UNSPECIFIED":
      return WorkflowRunEvent_Status.STATUS_UNSPECIFIED;
    case 1:
    case "STATUS_STARTED":
      return WorkflowRunEvent_Status.STATUS_STARTED;
    case 2:
    case "STATUS_SUCCEEDED":
      return WorkflowRunEvent_Status.STATUS_SUCCEEDED;
    case 3:
    case "STATUS_FAILED":
      return WorkflowRunEvent_Status.STATUS_FAILED;
    case 4:
    case "STATUS_CANCELED":
      return WorkflowRunEvent_Status.STATUS_CANCELED;
    case 5:
    case "STATUS_SKIPPED":
      return WorkflowRunEvent_Status.STATUS_SKIPPED;
    case -1:
    case "UNRECOGNIZED":
    default:
      return WorkflowRunEvent_Status.UNRECOGNIZED;
  }
}

export function workflowRunEvent_StatusToJSON(object: WorkflowRunEvent_Status): string {
  switch (object) {
    case WorkflowRunEvent_Status.STATUS_UNSPECIFIED:
      return "STATUS_UNSPECIFIED";
    case WorkflowRunEvent_Status.STATUS_STARTED:
      return "STATUS_STARTED";
    case WorkflowRunEvent_Status.STATUS_SUCCEEDED:
      return "STATUS_SUCCEEDED";
    case WorkflowRunEvent_Status.STATUS_FAILED:
      return "STATUS_FAILED";
    case WorkflowRunEvent_Status.STATUS_CANCELED:
      return "STATUS_CANCELED";
    case WorkflowRunEvent_Status.STATUS_SKIPPED:
      return "STATUS_SKIPPED";
    case WorkflowRunEvent_Status.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export interface WorkflowRunEvent_AttestationAttributes {
  contractName: string;
  contractRevision: number;
  runnerType: string;
  remoteState: boolean;
  cliVersion: string;
  attestationDigest: string;
  /** results of the attestation policies evaluated at init */
  policies?: WorkflowRunEvent_PolicyCounts;
  /**
   * the materials that the attestation expects, from the contract and its policy groups,
   * as init resolves them. Set on the start event.
   */
  expectedMaterials: WorkflowRunEvent_ExpectedMaterial[];
}

export interface WorkflowRunEvent_ExpectedMaterial {
  name: string;
  materialType: string;
  optional: boolean;
  /** set when the material is one of a group, of which one is required */
  group: string;
}

export interface WorkflowRunEvent_MaterialAttributes {
  name: string;
  materialType: string;
  /** value shown by attestation status, cut to 256 characters */
  value: string;
  digest: string;
  inContract: boolean;
  addedByCollector: boolean;
  policies?: WorkflowRunEvent_PolicyCounts;
  /**
   * key of the custom step that added the material, from attestation add --step.
   * It has the format of a custom key: letters, digits, _ and -, up to 64 characters.
   */
  step: string;
}

export interface WorkflowRunEvent_CustomAttributes {
  /**
   * progress of the step, for example 240 of 500 commits. A step reports its progress
   * with repeated started events.
   */
  progress?: WorkflowRunEvent_Progress;
}

export interface WorkflowRunEvent_Progress {
  current: number;
  total: number;
}

export interface WorkflowRunEvent_PolicyCounts {
  evaluated: number;
  passed: number;
  violated: number;
  skipped: number;
  violatedPolicies: string[];
}

export interface WorkflowRunServiceListRequest {
  /**
   * Filters
   * by workflow
   */
  workflowName: string;
  /** Not required since filtering by workflow and project is optional */
  projectName: string;
  /** by run status */
  status: RunStatus;
  /**
   * by project version (UUID).
   * Deprecated: use project_version_name together with project_name. A version
   * name is unique only within a project, so filtering by name is the canonical
   * and discoverable path; the UUID is kept for backward compatibility.
   *
   * @deprecated
   */
  projectVersion: string;
  /**
   * by project version name (e.g. v1.2.0). Requires project_name, since a
   * version name is unique only within a project.
   */
  projectVersionName: string;
  /**
   * by policy violations status
   * Deprecated: use policy_status (PolicyStatusFilter), which aligns 1:1 with
   * the canonical PolicyStatus enum. When both are set, policy_status wins.
   *
   * @deprecated
   */
  policyViolations: PolicyViolationsFilter;
  /** by canonical policy status */
  policyStatus: PolicyStatusFilter;
  /**
   * by whether the run had gates in effect (either a policy marked gate:true
   * or the contract using the ENFORCED blocking strategy)
   */
  policyGates: PolicyGatesFilter;
  /** pagination options */
  pagination?: CursorPaginationRequest;
}

export interface WorkflowRunServiceListResponse {
  result: WorkflowRunItem[];
  pagination?: CursorPaginationResponse;
}

export interface WorkflowRunServiceViewRequest {
  id?: string | undefined;
  digest?:
    | string
    | undefined;
  /** run verification */
  verify: boolean;
}

export interface WorkflowRunServiceGetProgressRequest {
  workflowRunId: string;
}

export interface WorkflowRunServiceGetProgressResponse {
  /**
   * Progress of a run in progress, built by the control plane from its events.
   * Not set for a finished run: the signed attestation is the source then.
   */
  progress?: WorkflowRunProgress;
  /** Timeline of the run, oldest first. Reported data, never part of the attestation. */
  events: WorkflowRunEvent[];
}

/** The progress of a run in progress, ready to show */
export interface WorkflowRunProgress {
  /** One row for each expected material, in contract order, then the materials not in the contract */
  materials: WorkflowRunProgress_Material[];
  /** Required materials, where a group of materials counts once */
  requiredTotal: number;
  requiredProvided: number;
  /** Results of the attestation policies evaluated at init */
  attestationPolicies?: WorkflowRunEvent_PolicyCounts;
}

export enum WorkflowRunProgress_Requirement {
  REQUIREMENT_UNSPECIFIED = 0,
  REQUIREMENT_REQUIRED = 1,
  REQUIREMENT_OPTIONAL = 2,
  REQUIREMENT_ONE_OF_GROUP = 3,
  REQUIREMENT_NOT_IN_CONTRACT = 4,
  UNRECOGNIZED = -1,
}

export function workflowRunProgress_RequirementFromJSON(object: any): WorkflowRunProgress_Requirement {
  switch (object) {
    case 0:
    case "REQUIREMENT_UNSPECIFIED":
      return WorkflowRunProgress_Requirement.REQUIREMENT_UNSPECIFIED;
    case 1:
    case "REQUIREMENT_REQUIRED":
      return WorkflowRunProgress_Requirement.REQUIREMENT_REQUIRED;
    case 2:
    case "REQUIREMENT_OPTIONAL":
      return WorkflowRunProgress_Requirement.REQUIREMENT_OPTIONAL;
    case 3:
    case "REQUIREMENT_ONE_OF_GROUP":
      return WorkflowRunProgress_Requirement.REQUIREMENT_ONE_OF_GROUP;
    case 4:
    case "REQUIREMENT_NOT_IN_CONTRACT":
      return WorkflowRunProgress_Requirement.REQUIREMENT_NOT_IN_CONTRACT;
    case -1:
    case "UNRECOGNIZED":
    default:
      return WorkflowRunProgress_Requirement.UNRECOGNIZED;
  }
}

export function workflowRunProgress_RequirementToJSON(object: WorkflowRunProgress_Requirement): string {
  switch (object) {
    case WorkflowRunProgress_Requirement.REQUIREMENT_UNSPECIFIED:
      return "REQUIREMENT_UNSPECIFIED";
    case WorkflowRunProgress_Requirement.REQUIREMENT_REQUIRED:
      return "REQUIREMENT_REQUIRED";
    case WorkflowRunProgress_Requirement.REQUIREMENT_OPTIONAL:
      return "REQUIREMENT_OPTIONAL";
    case WorkflowRunProgress_Requirement.REQUIREMENT_ONE_OF_GROUP:
      return "REQUIREMENT_ONE_OF_GROUP";
    case WorkflowRunProgress_Requirement.REQUIREMENT_NOT_IN_CONTRACT:
      return "REQUIREMENT_NOT_IN_CONTRACT";
    case WorkflowRunProgress_Requirement.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export enum WorkflowRunProgress_Status {
  STATUS_UNSPECIFIED = 0,
  /** STATUS_MISSING - No add of the material yet */
  STATUS_MISSING = 1,
  /** STATUS_PROVIDED - An add of the material succeeded */
  STATUS_PROVIDED = 2,
  /** STATUS_FAILED - Never provided, and the last add failed */
  STATUS_FAILED = 3,
  UNRECOGNIZED = -1,
}

export function workflowRunProgress_StatusFromJSON(object: any): WorkflowRunProgress_Status {
  switch (object) {
    case 0:
    case "STATUS_UNSPECIFIED":
      return WorkflowRunProgress_Status.STATUS_UNSPECIFIED;
    case 1:
    case "STATUS_MISSING":
      return WorkflowRunProgress_Status.STATUS_MISSING;
    case 2:
    case "STATUS_PROVIDED":
      return WorkflowRunProgress_Status.STATUS_PROVIDED;
    case 3:
    case "STATUS_FAILED":
      return WorkflowRunProgress_Status.STATUS_FAILED;
    case -1:
    case "UNRECOGNIZED":
    default:
      return WorkflowRunProgress_Status.UNRECOGNIZED;
  }
}

export function workflowRunProgress_StatusToJSON(object: WorkflowRunProgress_Status): string {
  switch (object) {
    case WorkflowRunProgress_Status.STATUS_UNSPECIFIED:
      return "STATUS_UNSPECIFIED";
    case WorkflowRunProgress_Status.STATUS_MISSING:
      return "STATUS_MISSING";
    case WorkflowRunProgress_Status.STATUS_PROVIDED:
      return "STATUS_PROVIDED";
    case WorkflowRunProgress_Status.STATUS_FAILED:
      return "STATUS_FAILED";
    case WorkflowRunProgress_Status.UNRECOGNIZED:
    default:
      return "UNRECOGNIZED";
  }
}

export interface WorkflowRunProgress_Material {
  name: string;
  materialType: string;
  requirement: WorkflowRunProgress_Requirement;
  /** Set when the requirement is ONE_OF_GROUP */
  group: string;
  status: WorkflowRunProgress_Status;
  /** Value and policy results of the last successful add */
  value: string;
  policies?: WorkflowRunEvent_PolicyCounts;
  /** Error of the last failed add, also after a successful one */
  lastError: string;
  failedAttempts: number;
}

export interface WorkflowRunServiceViewResponse {
  result?: WorkflowRunServiceViewResponse_Result;
}

export interface WorkflowRunServiceViewResponse_Result {
  orgName: string;
  workflowRun?: WorkflowRunItem;
  attestation?: AttestationItem;
  /** It will be nil if the verification is not possible (old or non-keyless attestations) */
  verification?: WorkflowRunServiceViewResponse_VerificationResult;
}

export interface WorkflowRunServiceViewResponse_VerificationResult {
  /** if it can be verified this will hold the result of the verification */
  verified: boolean;
  /** why it couldn't be verified, or the failure reason */
  failureReason: string;
}

export interface AttestationServiceGetUploadCredsRequest {
  workflowRunId: string;
}

export interface AttestationServiceGetUploadCredsResponse {
  result?: AttestationServiceGetUploadCredsResponse_Result;
}

export interface AttestationServiceGetUploadCredsResponse_Result {
  token: string;
  backend?: CASBackendItem;
}

function createBaseFindOrCreateWorkflowRequest(): FindOrCreateWorkflowRequest {
  return { workflowName: "", projectName: "", contractName: "", contractBytes: new Uint8Array(0) };
}

export const FindOrCreateWorkflowRequest = {
  encode(message: FindOrCreateWorkflowRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowName !== "") {
      writer.uint32(34).string(message.workflowName);
    }
    if (message.projectName !== "") {
      writer.uint32(42).string(message.projectName);
    }
    if (message.contractName !== "") {
      writer.uint32(50).string(message.contractName);
    }
    if (message.contractBytes.length !== 0) {
      writer.uint32(58).bytes(message.contractBytes);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): FindOrCreateWorkflowRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseFindOrCreateWorkflowRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 4:
          if (tag !== 34) {
            break;
          }

          message.workflowName = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.projectName = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.contractName = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.contractBytes = reader.bytes();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): FindOrCreateWorkflowRequest {
    return {
      workflowName: isSet(object.workflowName) ? String(object.workflowName) : "",
      projectName: isSet(object.projectName) ? String(object.projectName) : "",
      contractName: isSet(object.contractName) ? String(object.contractName) : "",
      contractBytes: isSet(object.contractBytes) ? bytesFromBase64(object.contractBytes) : new Uint8Array(0),
    };
  },

  toJSON(message: FindOrCreateWorkflowRequest): unknown {
    const obj: any = {};
    message.workflowName !== undefined && (obj.workflowName = message.workflowName);
    message.projectName !== undefined && (obj.projectName = message.projectName);
    message.contractName !== undefined && (obj.contractName = message.contractName);
    message.contractBytes !== undefined &&
      (obj.contractBytes = base64FromBytes(
        message.contractBytes !== undefined ? message.contractBytes : new Uint8Array(0),
      ));
    return obj;
  },

  create<I extends Exact<DeepPartial<FindOrCreateWorkflowRequest>, I>>(base?: I): FindOrCreateWorkflowRequest {
    return FindOrCreateWorkflowRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<FindOrCreateWorkflowRequest>, I>>(object: I): FindOrCreateWorkflowRequest {
    const message = createBaseFindOrCreateWorkflowRequest();
    message.workflowName = object.workflowName ?? "";
    message.projectName = object.projectName ?? "";
    message.contractName = object.contractName ?? "";
    message.contractBytes = object.contractBytes ?? new Uint8Array(0);
    return message;
  },
};

function createBaseFindOrCreateWorkflowResponse(): FindOrCreateWorkflowResponse {
  return { result: undefined };
}

export const FindOrCreateWorkflowResponse = {
  encode(message: FindOrCreateWorkflowResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.result !== undefined) {
      WorkflowItem.encode(message.result, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): FindOrCreateWorkflowResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseFindOrCreateWorkflowResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result = WorkflowItem.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): FindOrCreateWorkflowResponse {
    return { result: isSet(object.result) ? WorkflowItem.fromJSON(object.result) : undefined };
  },

  toJSON(message: FindOrCreateWorkflowResponse): unknown {
    const obj: any = {};
    message.result !== undefined && (obj.result = message.result ? WorkflowItem.toJSON(message.result) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<FindOrCreateWorkflowResponse>, I>>(base?: I): FindOrCreateWorkflowResponse {
    return FindOrCreateWorkflowResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<FindOrCreateWorkflowResponse>, I>>(object: I): FindOrCreateWorkflowResponse {
    const message = createBaseFindOrCreateWorkflowResponse();
    message.result = (object.result !== undefined && object.result !== null)
      ? WorkflowItem.fromPartial(object.result)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceGetPolicyRequest(): AttestationServiceGetPolicyRequest {
  return { provider: "", policyName: "", orgName: "" };
}

export const AttestationServiceGetPolicyRequest = {
  encode(message: AttestationServiceGetPolicyRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.provider !== "") {
      writer.uint32(10).string(message.provider);
    }
    if (message.policyName !== "") {
      writer.uint32(18).string(message.policyName);
    }
    if (message.orgName !== "") {
      writer.uint32(26).string(message.orgName);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetPolicyRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetPolicyRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.provider = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.policyName = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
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

  fromJSON(object: any): AttestationServiceGetPolicyRequest {
    return {
      provider: isSet(object.provider) ? String(object.provider) : "",
      policyName: isSet(object.policyName) ? String(object.policyName) : "",
      orgName: isSet(object.orgName) ? String(object.orgName) : "",
    };
  },

  toJSON(message: AttestationServiceGetPolicyRequest): unknown {
    const obj: any = {};
    message.provider !== undefined && (obj.provider = message.provider);
    message.policyName !== undefined && (obj.policyName = message.policyName);
    message.orgName !== undefined && (obj.orgName = message.orgName);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetPolicyRequest>, I>>(
    base?: I,
  ): AttestationServiceGetPolicyRequest {
    return AttestationServiceGetPolicyRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetPolicyRequest>, I>>(
    object: I,
  ): AttestationServiceGetPolicyRequest {
    const message = createBaseAttestationServiceGetPolicyRequest();
    message.provider = object.provider ?? "";
    message.policyName = object.policyName ?? "";
    message.orgName = object.orgName ?? "";
    return message;
  },
};

function createBaseAttestationServiceGetPolicyResponse(): AttestationServiceGetPolicyResponse {
  return { policy: undefined, reference: undefined };
}

export const AttestationServiceGetPolicyResponse = {
  encode(message: AttestationServiceGetPolicyResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.policy !== undefined) {
      Policy.encode(message.policy, writer.uint32(10).fork()).ldelim();
    }
    if (message.reference !== undefined) {
      RemotePolicyReference.encode(message.reference, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetPolicyResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetPolicyResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.policy = Policy.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.reference = RemotePolicyReference.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetPolicyResponse {
    return {
      policy: isSet(object.policy) ? Policy.fromJSON(object.policy) : undefined,
      reference: isSet(object.reference) ? RemotePolicyReference.fromJSON(object.reference) : undefined,
    };
  },

  toJSON(message: AttestationServiceGetPolicyResponse): unknown {
    const obj: any = {};
    message.policy !== undefined && (obj.policy = message.policy ? Policy.toJSON(message.policy) : undefined);
    message.reference !== undefined &&
      (obj.reference = message.reference ? RemotePolicyReference.toJSON(message.reference) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetPolicyResponse>, I>>(
    base?: I,
  ): AttestationServiceGetPolicyResponse {
    return AttestationServiceGetPolicyResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetPolicyResponse>, I>>(
    object: I,
  ): AttestationServiceGetPolicyResponse {
    const message = createBaseAttestationServiceGetPolicyResponse();
    message.policy = (object.policy !== undefined && object.policy !== null)
      ? Policy.fromPartial(object.policy)
      : undefined;
    message.reference = (object.reference !== undefined && object.reference !== null)
      ? RemotePolicyReference.fromPartial(object.reference)
      : undefined;
    return message;
  },
};

function createBaseRemotePolicyReference(): RemotePolicyReference {
  return { url: "", digest: "" };
}

export const RemotePolicyReference = {
  encode(message: RemotePolicyReference, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.url !== "") {
      writer.uint32(10).string(message.url);
    }
    if (message.digest !== "") {
      writer.uint32(18).string(message.digest);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): RemotePolicyReference {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseRemotePolicyReference();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.url = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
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

  fromJSON(object: any): RemotePolicyReference {
    return {
      url: isSet(object.url) ? String(object.url) : "",
      digest: isSet(object.digest) ? String(object.digest) : "",
    };
  },

  toJSON(message: RemotePolicyReference): unknown {
    const obj: any = {};
    message.url !== undefined && (obj.url = message.url);
    message.digest !== undefined && (obj.digest = message.digest);
    return obj;
  },

  create<I extends Exact<DeepPartial<RemotePolicyReference>, I>>(base?: I): RemotePolicyReference {
    return RemotePolicyReference.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<RemotePolicyReference>, I>>(object: I): RemotePolicyReference {
    const message = createBaseRemotePolicyReference();
    message.url = object.url ?? "";
    message.digest = object.digest ?? "";
    return message;
  },
};

function createBaseAttestationServiceGetPolicyGroupRequest(): AttestationServiceGetPolicyGroupRequest {
  return { provider: "", groupName: "", orgName: "" };
}

export const AttestationServiceGetPolicyGroupRequest = {
  encode(message: AttestationServiceGetPolicyGroupRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.provider !== "") {
      writer.uint32(10).string(message.provider);
    }
    if (message.groupName !== "") {
      writer.uint32(18).string(message.groupName);
    }
    if (message.orgName !== "") {
      writer.uint32(26).string(message.orgName);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetPolicyGroupRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetPolicyGroupRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.provider = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.groupName = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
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

  fromJSON(object: any): AttestationServiceGetPolicyGroupRequest {
    return {
      provider: isSet(object.provider) ? String(object.provider) : "",
      groupName: isSet(object.groupName) ? String(object.groupName) : "",
      orgName: isSet(object.orgName) ? String(object.orgName) : "",
    };
  },

  toJSON(message: AttestationServiceGetPolicyGroupRequest): unknown {
    const obj: any = {};
    message.provider !== undefined && (obj.provider = message.provider);
    message.groupName !== undefined && (obj.groupName = message.groupName);
    message.orgName !== undefined && (obj.orgName = message.orgName);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetPolicyGroupRequest>, I>>(
    base?: I,
  ): AttestationServiceGetPolicyGroupRequest {
    return AttestationServiceGetPolicyGroupRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetPolicyGroupRequest>, I>>(
    object: I,
  ): AttestationServiceGetPolicyGroupRequest {
    const message = createBaseAttestationServiceGetPolicyGroupRequest();
    message.provider = object.provider ?? "";
    message.groupName = object.groupName ?? "";
    message.orgName = object.orgName ?? "";
    return message;
  },
};

function createBaseAttestationServiceGetPolicyGroupResponse(): AttestationServiceGetPolicyGroupResponse {
  return { group: undefined, reference: undefined };
}

export const AttestationServiceGetPolicyGroupResponse = {
  encode(message: AttestationServiceGetPolicyGroupResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.group !== undefined) {
      PolicyGroup.encode(message.group, writer.uint32(10).fork()).ldelim();
    }
    if (message.reference !== undefined) {
      RemotePolicyReference.encode(message.reference, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetPolicyGroupResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetPolicyGroupResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.group = PolicyGroup.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.reference = RemotePolicyReference.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetPolicyGroupResponse {
    return {
      group: isSet(object.group) ? PolicyGroup.fromJSON(object.group) : undefined,
      reference: isSet(object.reference) ? RemotePolicyReference.fromJSON(object.reference) : undefined,
    };
  },

  toJSON(message: AttestationServiceGetPolicyGroupResponse): unknown {
    const obj: any = {};
    message.group !== undefined && (obj.group = message.group ? PolicyGroup.toJSON(message.group) : undefined);
    message.reference !== undefined &&
      (obj.reference = message.reference ? RemotePolicyReference.toJSON(message.reference) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetPolicyGroupResponse>, I>>(
    base?: I,
  ): AttestationServiceGetPolicyGroupResponse {
    return AttestationServiceGetPolicyGroupResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetPolicyGroupResponse>, I>>(
    object: I,
  ): AttestationServiceGetPolicyGroupResponse {
    const message = createBaseAttestationServiceGetPolicyGroupResponse();
    message.group = (object.group !== undefined && object.group !== null)
      ? PolicyGroup.fromPartial(object.group)
      : undefined;
    message.reference = (object.reference !== undefined && object.reference !== null)
      ? RemotePolicyReference.fromPartial(object.reference)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceGetContractRequest(): AttestationServiceGetContractRequest {
  return { contractRevision: 0, workflowName: "", projectName: "" };
}

export const AttestationServiceGetContractRequest = {
  encode(message: AttestationServiceGetContractRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.contractRevision !== 0) {
      writer.uint32(8).int32(message.contractRevision);
    }
    if (message.workflowName !== "") {
      writer.uint32(18).string(message.workflowName);
    }
    if (message.projectName !== "") {
      writer.uint32(26).string(message.projectName);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetContractRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetContractRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.contractRevision = reader.int32();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.workflowName = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.projectName = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetContractRequest {
    return {
      contractRevision: isSet(object.contractRevision) ? Number(object.contractRevision) : 0,
      workflowName: isSet(object.workflowName) ? String(object.workflowName) : "",
      projectName: isSet(object.projectName) ? String(object.projectName) : "",
    };
  },

  toJSON(message: AttestationServiceGetContractRequest): unknown {
    const obj: any = {};
    message.contractRevision !== undefined && (obj.contractRevision = Math.round(message.contractRevision));
    message.workflowName !== undefined && (obj.workflowName = message.workflowName);
    message.projectName !== undefined && (obj.projectName = message.projectName);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetContractRequest>, I>>(
    base?: I,
  ): AttestationServiceGetContractRequest {
    return AttestationServiceGetContractRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetContractRequest>, I>>(
    object: I,
  ): AttestationServiceGetContractRequest {
    const message = createBaseAttestationServiceGetContractRequest();
    message.contractRevision = object.contractRevision ?? 0;
    message.workflowName = object.workflowName ?? "";
    message.projectName = object.projectName ?? "";
    return message;
  },
};

function createBaseAttestationServiceGetContractResponse(): AttestationServiceGetContractResponse {
  return { result: undefined };
}

export const AttestationServiceGetContractResponse = {
  encode(message: AttestationServiceGetContractResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.result !== undefined) {
      AttestationServiceGetContractResponse_Result.encode(message.result, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetContractResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetContractResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result = AttestationServiceGetContractResponse_Result.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetContractResponse {
    return {
      result: isSet(object.result) ? AttestationServiceGetContractResponse_Result.fromJSON(object.result) : undefined,
    };
  },

  toJSON(message: AttestationServiceGetContractResponse): unknown {
    const obj: any = {};
    message.result !== undefined &&
      (obj.result = message.result ? AttestationServiceGetContractResponse_Result.toJSON(message.result) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetContractResponse>, I>>(
    base?: I,
  ): AttestationServiceGetContractResponse {
    return AttestationServiceGetContractResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetContractResponse>, I>>(
    object: I,
  ): AttestationServiceGetContractResponse {
    const message = createBaseAttestationServiceGetContractResponse();
    message.result = (object.result !== undefined && object.result !== null)
      ? AttestationServiceGetContractResponse_Result.fromPartial(object.result)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceGetContractResponse_Result(): AttestationServiceGetContractResponse_Result {
  return { workflow: undefined, contract: undefined };
}

export const AttestationServiceGetContractResponse_Result = {
  encode(message: AttestationServiceGetContractResponse_Result, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflow !== undefined) {
      WorkflowItem.encode(message.workflow, writer.uint32(10).fork()).ldelim();
    }
    if (message.contract !== undefined) {
      WorkflowContractVersionItem.encode(message.contract, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetContractResponse_Result {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetContractResponse_Result();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflow = WorkflowItem.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.contract = WorkflowContractVersionItem.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetContractResponse_Result {
    return {
      workflow: isSet(object.workflow) ? WorkflowItem.fromJSON(object.workflow) : undefined,
      contract: isSet(object.contract) ? WorkflowContractVersionItem.fromJSON(object.contract) : undefined,
    };
  },

  toJSON(message: AttestationServiceGetContractResponse_Result): unknown {
    const obj: any = {};
    message.workflow !== undefined &&
      (obj.workflow = message.workflow ? WorkflowItem.toJSON(message.workflow) : undefined);
    message.contract !== undefined &&
      (obj.contract = message.contract ? WorkflowContractVersionItem.toJSON(message.contract) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetContractResponse_Result>, I>>(
    base?: I,
  ): AttestationServiceGetContractResponse_Result {
    return AttestationServiceGetContractResponse_Result.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetContractResponse_Result>, I>>(
    object: I,
  ): AttestationServiceGetContractResponse_Result {
    const message = createBaseAttestationServiceGetContractResponse_Result();
    message.workflow = (object.workflow !== undefined && object.workflow !== null)
      ? WorkflowItem.fromPartial(object.workflow)
      : undefined;
    message.contract = (object.contract !== undefined && object.contract !== null)
      ? WorkflowContractVersionItem.fromPartial(object.contract)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceInitRequest(): AttestationServiceInitRequest {
  return {
    contractRevision: 0,
    jobUrl: "",
    runner: 0,
    workflowName: "",
    projectName: "",
    projectVersion: "",
    requireExistingVersion: false,
    useLatestVersion: false,
    markAsLatest: undefined,
  };
}

export const AttestationServiceInitRequest = {
  encode(message: AttestationServiceInitRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.contractRevision !== 0) {
      writer.uint32(8).int32(message.contractRevision);
    }
    if (message.jobUrl !== "") {
      writer.uint32(18).string(message.jobUrl);
    }
    if (message.runner !== 0) {
      writer.uint32(24).int32(message.runner);
    }
    if (message.workflowName !== "") {
      writer.uint32(34).string(message.workflowName);
    }
    if (message.projectName !== "") {
      writer.uint32(42).string(message.projectName);
    }
    if (message.projectVersion !== "") {
      writer.uint32(50).string(message.projectVersion);
    }
    if (message.requireExistingVersion === true) {
      writer.uint32(56).bool(message.requireExistingVersion);
    }
    if (message.useLatestVersion === true) {
      writer.uint32(64).bool(message.useLatestVersion);
    }
    if (message.markAsLatest !== undefined) {
      writer.uint32(72).bool(message.markAsLatest);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceInitRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceInitRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.contractRevision = reader.int32();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.jobUrl = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.runner = reader.int32() as any;
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.workflowName = reader.string();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.projectName = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.projectVersion = reader.string();
          continue;
        case 7:
          if (tag !== 56) {
            break;
          }

          message.requireExistingVersion = reader.bool();
          continue;
        case 8:
          if (tag !== 64) {
            break;
          }

          message.useLatestVersion = reader.bool();
          continue;
        case 9:
          if (tag !== 72) {
            break;
          }

          message.markAsLatest = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceInitRequest {
    return {
      contractRevision: isSet(object.contractRevision) ? Number(object.contractRevision) : 0,
      jobUrl: isSet(object.jobUrl) ? String(object.jobUrl) : "",
      runner: isSet(object.runner) ? craftingSchema_Runner_RunnerTypeFromJSON(object.runner) : 0,
      workflowName: isSet(object.workflowName) ? String(object.workflowName) : "",
      projectName: isSet(object.projectName) ? String(object.projectName) : "",
      projectVersion: isSet(object.projectVersion) ? String(object.projectVersion) : "",
      requireExistingVersion: isSet(object.requireExistingVersion) ? Boolean(object.requireExistingVersion) : false,
      useLatestVersion: isSet(object.useLatestVersion) ? Boolean(object.useLatestVersion) : false,
      markAsLatest: isSet(object.markAsLatest) ? Boolean(object.markAsLatest) : undefined,
    };
  },

  toJSON(message: AttestationServiceInitRequest): unknown {
    const obj: any = {};
    message.contractRevision !== undefined && (obj.contractRevision = Math.round(message.contractRevision));
    message.jobUrl !== undefined && (obj.jobUrl = message.jobUrl);
    message.runner !== undefined && (obj.runner = craftingSchema_Runner_RunnerTypeToJSON(message.runner));
    message.workflowName !== undefined && (obj.workflowName = message.workflowName);
    message.projectName !== undefined && (obj.projectName = message.projectName);
    message.projectVersion !== undefined && (obj.projectVersion = message.projectVersion);
    message.requireExistingVersion !== undefined && (obj.requireExistingVersion = message.requireExistingVersion);
    message.useLatestVersion !== undefined && (obj.useLatestVersion = message.useLatestVersion);
    message.markAsLatest !== undefined && (obj.markAsLatest = message.markAsLatest);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceInitRequest>, I>>(base?: I): AttestationServiceInitRequest {
    return AttestationServiceInitRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceInitRequest>, I>>(
    object: I,
  ): AttestationServiceInitRequest {
    const message = createBaseAttestationServiceInitRequest();
    message.contractRevision = object.contractRevision ?? 0;
    message.jobUrl = object.jobUrl ?? "";
    message.runner = object.runner ?? 0;
    message.workflowName = object.workflowName ?? "";
    message.projectName = object.projectName ?? "";
    message.projectVersion = object.projectVersion ?? "";
    message.requireExistingVersion = object.requireExistingVersion ?? false;
    message.useLatestVersion = object.useLatestVersion ?? false;
    message.markAsLatest = object.markAsLatest ?? undefined;
    return message;
  },
};

function createBaseAttestationServiceInitResponse(): AttestationServiceInitResponse {
  return { result: undefined };
}

export const AttestationServiceInitResponse = {
  encode(message: AttestationServiceInitResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.result !== undefined) {
      AttestationServiceInitResponse_Result.encode(message.result, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceInitResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceInitResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result = AttestationServiceInitResponse_Result.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceInitResponse {
    return { result: isSet(object.result) ? AttestationServiceInitResponse_Result.fromJSON(object.result) : undefined };
  },

  toJSON(message: AttestationServiceInitResponse): unknown {
    const obj: any = {};
    message.result !== undefined &&
      (obj.result = message.result ? AttestationServiceInitResponse_Result.toJSON(message.result) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceInitResponse>, I>>(base?: I): AttestationServiceInitResponse {
    return AttestationServiceInitResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceInitResponse>, I>>(
    object: I,
  ): AttestationServiceInitResponse {
    const message = createBaseAttestationServiceInitResponse();
    message.result = (object.result !== undefined && object.result !== null)
      ? AttestationServiceInitResponse_Result.fromPartial(object.result)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceInitResponse_Result(): AttestationServiceInitResponse_Result {
  return {
    workflowRun: undefined,
    organization: "",
    blockOnPolicyViolation: false,
    signingOptions: undefined,
    policiesAllowedHostnames: [],
    uiDashboardUrl: "",
    enableAiAgentCollector: false,
    skipRunnerEnvVars: false,
    redactedEnvVars: [],
  };
}

export const AttestationServiceInitResponse_Result = {
  encode(message: AttestationServiceInitResponse_Result, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowRun !== undefined) {
      WorkflowRunItem.encode(message.workflowRun, writer.uint32(18).fork()).ldelim();
    }
    if (message.organization !== "") {
      writer.uint32(26).string(message.organization);
    }
    if (message.blockOnPolicyViolation === true) {
      writer.uint32(32).bool(message.blockOnPolicyViolation);
    }
    if (message.signingOptions !== undefined) {
      AttestationServiceInitResponse_SigningOptions.encode(message.signingOptions, writer.uint32(42).fork()).ldelim();
    }
    for (const v of message.policiesAllowedHostnames) {
      writer.uint32(50).string(v!);
    }
    if (message.uiDashboardUrl !== "") {
      writer.uint32(58).string(message.uiDashboardUrl);
    }
    if (message.enableAiAgentCollector === true) {
      writer.uint32(64).bool(message.enableAiAgentCollector);
    }
    if (message.skipRunnerEnvVars === true) {
      writer.uint32(72).bool(message.skipRunnerEnvVars);
    }
    for (const v of message.redactedEnvVars) {
      writer.uint32(82).string(v!);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceInitResponse_Result {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceInitResponse_Result();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 2:
          if (tag !== 18) {
            break;
          }

          message.workflowRun = WorkflowRunItem.decode(reader, reader.uint32());
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.organization = reader.string();
          continue;
        case 4:
          if (tag !== 32) {
            break;
          }

          message.blockOnPolicyViolation = reader.bool();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.signingOptions = AttestationServiceInitResponse_SigningOptions.decode(reader, reader.uint32());
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.policiesAllowedHostnames.push(reader.string());
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.uiDashboardUrl = reader.string();
          continue;
        case 8:
          if (tag !== 64) {
            break;
          }

          message.enableAiAgentCollector = reader.bool();
          continue;
        case 9:
          if (tag !== 72) {
            break;
          }

          message.skipRunnerEnvVars = reader.bool();
          continue;
        case 10:
          if (tag !== 82) {
            break;
          }

          message.redactedEnvVars.push(reader.string());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceInitResponse_Result {
    return {
      workflowRun: isSet(object.workflowRun) ? WorkflowRunItem.fromJSON(object.workflowRun) : undefined,
      organization: isSet(object.organization) ? String(object.organization) : "",
      blockOnPolicyViolation: isSet(object.blockOnPolicyViolation) ? Boolean(object.blockOnPolicyViolation) : false,
      signingOptions: isSet(object.signingOptions)
        ? AttestationServiceInitResponse_SigningOptions.fromJSON(object.signingOptions)
        : undefined,
      policiesAllowedHostnames: Array.isArray(object?.policiesAllowedHostnames)
        ? object.policiesAllowedHostnames.map((e: any) => String(e))
        : [],
      uiDashboardUrl: isSet(object.uiDashboardUrl) ? String(object.uiDashboardUrl) : "",
      enableAiAgentCollector: isSet(object.enableAiAgentCollector) ? Boolean(object.enableAiAgentCollector) : false,
      skipRunnerEnvVars: isSet(object.skipRunnerEnvVars) ? Boolean(object.skipRunnerEnvVars) : false,
      redactedEnvVars: Array.isArray(object?.redactedEnvVars) ? object.redactedEnvVars.map((e: any) => String(e)) : [],
    };
  },

  toJSON(message: AttestationServiceInitResponse_Result): unknown {
    const obj: any = {};
    message.workflowRun !== undefined &&
      (obj.workflowRun = message.workflowRun ? WorkflowRunItem.toJSON(message.workflowRun) : undefined);
    message.organization !== undefined && (obj.organization = message.organization);
    message.blockOnPolicyViolation !== undefined && (obj.blockOnPolicyViolation = message.blockOnPolicyViolation);
    message.signingOptions !== undefined && (obj.signingOptions = message.signingOptions
      ? AttestationServiceInitResponse_SigningOptions.toJSON(message.signingOptions)
      : undefined);
    if (message.policiesAllowedHostnames) {
      obj.policiesAllowedHostnames = message.policiesAllowedHostnames.map((e) => e);
    } else {
      obj.policiesAllowedHostnames = [];
    }
    message.uiDashboardUrl !== undefined && (obj.uiDashboardUrl = message.uiDashboardUrl);
    message.enableAiAgentCollector !== undefined && (obj.enableAiAgentCollector = message.enableAiAgentCollector);
    message.skipRunnerEnvVars !== undefined && (obj.skipRunnerEnvVars = message.skipRunnerEnvVars);
    if (message.redactedEnvVars) {
      obj.redactedEnvVars = message.redactedEnvVars.map((e) => e);
    } else {
      obj.redactedEnvVars = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceInitResponse_Result>, I>>(
    base?: I,
  ): AttestationServiceInitResponse_Result {
    return AttestationServiceInitResponse_Result.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceInitResponse_Result>, I>>(
    object: I,
  ): AttestationServiceInitResponse_Result {
    const message = createBaseAttestationServiceInitResponse_Result();
    message.workflowRun = (object.workflowRun !== undefined && object.workflowRun !== null)
      ? WorkflowRunItem.fromPartial(object.workflowRun)
      : undefined;
    message.organization = object.organization ?? "";
    message.blockOnPolicyViolation = object.blockOnPolicyViolation ?? false;
    message.signingOptions = (object.signingOptions !== undefined && object.signingOptions !== null)
      ? AttestationServiceInitResponse_SigningOptions.fromPartial(object.signingOptions)
      : undefined;
    message.policiesAllowedHostnames = object.policiesAllowedHostnames?.map((e) => e) || [];
    message.uiDashboardUrl = object.uiDashboardUrl ?? "";
    message.enableAiAgentCollector = object.enableAiAgentCollector ?? false;
    message.skipRunnerEnvVars = object.skipRunnerEnvVars ?? false;
    message.redactedEnvVars = object.redactedEnvVars?.map((e) => e) || [];
    return message;
  },
};

function createBaseAttestationServiceInitResponse_SigningOptions(): AttestationServiceInitResponse_SigningOptions {
  return { timestampAuthorityUrl: "", signingCa: "" };
}

export const AttestationServiceInitResponse_SigningOptions = {
  encode(message: AttestationServiceInitResponse_SigningOptions, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.timestampAuthorityUrl !== "") {
      writer.uint32(10).string(message.timestampAuthorityUrl);
    }
    if (message.signingCa !== "") {
      writer.uint32(18).string(message.signingCa);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceInitResponse_SigningOptions {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceInitResponse_SigningOptions();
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

  fromJSON(object: any): AttestationServiceInitResponse_SigningOptions {
    return {
      timestampAuthorityUrl: isSet(object.timestampAuthorityUrl) ? String(object.timestampAuthorityUrl) : "",
      signingCa: isSet(object.signingCa) ? String(object.signingCa) : "",
    };
  },

  toJSON(message: AttestationServiceInitResponse_SigningOptions): unknown {
    const obj: any = {};
    message.timestampAuthorityUrl !== undefined && (obj.timestampAuthorityUrl = message.timestampAuthorityUrl);
    message.signingCa !== undefined && (obj.signingCa = message.signingCa);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceInitResponse_SigningOptions>, I>>(
    base?: I,
  ): AttestationServiceInitResponse_SigningOptions {
    return AttestationServiceInitResponse_SigningOptions.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceInitResponse_SigningOptions>, I>>(
    object: I,
  ): AttestationServiceInitResponse_SigningOptions {
    const message = createBaseAttestationServiceInitResponse_SigningOptions();
    message.timestampAuthorityUrl = object.timestampAuthorityUrl ?? "";
    message.signingCa = object.signingCa ?? "";
    return message;
  },
};

function createBaseAttestationServiceStoreRequest(): AttestationServiceStoreRequest {
  return { attestationBundle: new Uint8Array(0), workflowRunId: "", markVersionAsReleased: undefined };
}

export const AttestationServiceStoreRequest = {
  encode(message: AttestationServiceStoreRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.attestationBundle.length !== 0) {
      writer.uint32(42).bytes(message.attestationBundle);
    }
    if (message.workflowRunId !== "") {
      writer.uint32(18).string(message.workflowRunId);
    }
    if (message.markVersionAsReleased !== undefined) {
      writer.uint32(24).bool(message.markVersionAsReleased);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceStoreRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceStoreRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 5:
          if (tag !== 42) {
            break;
          }

          message.attestationBundle = reader.bytes();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.workflowRunId = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.markVersionAsReleased = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceStoreRequest {
    return {
      attestationBundle: isSet(object.attestationBundle)
        ? bytesFromBase64(object.attestationBundle)
        : new Uint8Array(0),
      workflowRunId: isSet(object.workflowRunId) ? String(object.workflowRunId) : "",
      markVersionAsReleased: isSet(object.markVersionAsReleased) ? Boolean(object.markVersionAsReleased) : undefined,
    };
  },

  toJSON(message: AttestationServiceStoreRequest): unknown {
    const obj: any = {};
    message.attestationBundle !== undefined &&
      (obj.attestationBundle = base64FromBytes(
        message.attestationBundle !== undefined ? message.attestationBundle : new Uint8Array(0),
      ));
    message.workflowRunId !== undefined && (obj.workflowRunId = message.workflowRunId);
    message.markVersionAsReleased !== undefined && (obj.markVersionAsReleased = message.markVersionAsReleased);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceStoreRequest>, I>>(base?: I): AttestationServiceStoreRequest {
    return AttestationServiceStoreRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceStoreRequest>, I>>(
    object: I,
  ): AttestationServiceStoreRequest {
    const message = createBaseAttestationServiceStoreRequest();
    message.attestationBundle = object.attestationBundle ?? new Uint8Array(0);
    message.workflowRunId = object.workflowRunId ?? "";
    message.markVersionAsReleased = object.markVersionAsReleased ?? undefined;
    return message;
  },
};

function createBaseAttestationServiceStoreResponse(): AttestationServiceStoreResponse {
  return { result: undefined };
}

export const AttestationServiceStoreResponse = {
  encode(message: AttestationServiceStoreResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.result !== undefined) {
      AttestationServiceStoreResponse_Result.encode(message.result, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceStoreResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceStoreResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result = AttestationServiceStoreResponse_Result.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceStoreResponse {
    return {
      result: isSet(object.result) ? AttestationServiceStoreResponse_Result.fromJSON(object.result) : undefined,
    };
  },

  toJSON(message: AttestationServiceStoreResponse): unknown {
    const obj: any = {};
    message.result !== undefined &&
      (obj.result = message.result ? AttestationServiceStoreResponse_Result.toJSON(message.result) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceStoreResponse>, I>>(base?: I): AttestationServiceStoreResponse {
    return AttestationServiceStoreResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceStoreResponse>, I>>(
    object: I,
  ): AttestationServiceStoreResponse {
    const message = createBaseAttestationServiceStoreResponse();
    message.result = (object.result !== undefined && object.result !== null)
      ? AttestationServiceStoreResponse_Result.fromPartial(object.result)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceStoreResponse_Result(): AttestationServiceStoreResponse_Result {
  return { digest: "" };
}

export const AttestationServiceStoreResponse_Result = {
  encode(message: AttestationServiceStoreResponse_Result, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.digest !== "") {
      writer.uint32(18).string(message.digest);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceStoreResponse_Result {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceStoreResponse_Result();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 2:
          if (tag !== 18) {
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

  fromJSON(object: any): AttestationServiceStoreResponse_Result {
    return { digest: isSet(object.digest) ? String(object.digest) : "" };
  },

  toJSON(message: AttestationServiceStoreResponse_Result): unknown {
    const obj: any = {};
    message.digest !== undefined && (obj.digest = message.digest);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceStoreResponse_Result>, I>>(
    base?: I,
  ): AttestationServiceStoreResponse_Result {
    return AttestationServiceStoreResponse_Result.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceStoreResponse_Result>, I>>(
    object: I,
  ): AttestationServiceStoreResponse_Result {
    const message = createBaseAttestationServiceStoreResponse_Result();
    message.digest = object.digest ?? "";
    return message;
  },
};

function createBaseAttestationServiceCancelRequest(): AttestationServiceCancelRequest {
  return { workflowRunId: "", trigger: 0, reason: "" };
}

export const AttestationServiceCancelRequest = {
  encode(message: AttestationServiceCancelRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowRunId !== "") {
      writer.uint32(10).string(message.workflowRunId);
    }
    if (message.trigger !== 0) {
      writer.uint32(16).int32(message.trigger);
    }
    if (message.reason !== "") {
      writer.uint32(26).string(message.reason);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceCancelRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceCancelRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowRunId = reader.string();
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.trigger = reader.int32() as any;
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.reason = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceCancelRequest {
    return {
      workflowRunId: isSet(object.workflowRunId) ? String(object.workflowRunId) : "",
      trigger: isSet(object.trigger) ? attestationServiceCancelRequest_TriggerTypeFromJSON(object.trigger) : 0,
      reason: isSet(object.reason) ? String(object.reason) : "",
    };
  },

  toJSON(message: AttestationServiceCancelRequest): unknown {
    const obj: any = {};
    message.workflowRunId !== undefined && (obj.workflowRunId = message.workflowRunId);
    message.trigger !== undefined && (obj.trigger = attestationServiceCancelRequest_TriggerTypeToJSON(message.trigger));
    message.reason !== undefined && (obj.reason = message.reason);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceCancelRequest>, I>>(base?: I): AttestationServiceCancelRequest {
    return AttestationServiceCancelRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceCancelRequest>, I>>(
    object: I,
  ): AttestationServiceCancelRequest {
    const message = createBaseAttestationServiceCancelRequest();
    message.workflowRunId = object.workflowRunId ?? "";
    message.trigger = object.trigger ?? 0;
    message.reason = object.reason ?? "";
    return message;
  },
};

function createBaseAttestationServiceCancelResponse(): AttestationServiceCancelResponse {
  return {};
}

export const AttestationServiceCancelResponse = {
  encode(_: AttestationServiceCancelResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceCancelResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceCancelResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(_: any): AttestationServiceCancelResponse {
    return {};
  },

  toJSON(_: AttestationServiceCancelResponse): unknown {
    const obj: any = {};
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceCancelResponse>, I>>(
    base?: I,
  ): AttestationServiceCancelResponse {
    return AttestationServiceCancelResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceCancelResponse>, I>>(
    _: I,
  ): AttestationServiceCancelResponse {
    const message = createBaseAttestationServiceCancelResponse();
    return message;
  },
};

function createBaseAttestationServiceRecordEventRequest(): AttestationServiceRecordEventRequest {
  return { workflowRunId: "", event: undefined };
}

export const AttestationServiceRecordEventRequest = {
  encode(message: AttestationServiceRecordEventRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowRunId !== "") {
      writer.uint32(10).string(message.workflowRunId);
    }
    if (message.event !== undefined) {
      WorkflowRunEvent.encode(message.event, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceRecordEventRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceRecordEventRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowRunId = reader.string();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.event = WorkflowRunEvent.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceRecordEventRequest {
    return {
      workflowRunId: isSet(object.workflowRunId) ? String(object.workflowRunId) : "",
      event: isSet(object.event) ? WorkflowRunEvent.fromJSON(object.event) : undefined,
    };
  },

  toJSON(message: AttestationServiceRecordEventRequest): unknown {
    const obj: any = {};
    message.workflowRunId !== undefined && (obj.workflowRunId = message.workflowRunId);
    message.event !== undefined && (obj.event = message.event ? WorkflowRunEvent.toJSON(message.event) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceRecordEventRequest>, I>>(
    base?: I,
  ): AttestationServiceRecordEventRequest {
    return AttestationServiceRecordEventRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceRecordEventRequest>, I>>(
    object: I,
  ): AttestationServiceRecordEventRequest {
    const message = createBaseAttestationServiceRecordEventRequest();
    message.workflowRunId = object.workflowRunId ?? "";
    message.event = (object.event !== undefined && object.event !== null)
      ? WorkflowRunEvent.fromPartial(object.event)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceRecordEventResponse(): AttestationServiceRecordEventResponse {
  return {};
}

export const AttestationServiceRecordEventResponse = {
  encode(_: AttestationServiceRecordEventResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceRecordEventResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceRecordEventResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(_: any): AttestationServiceRecordEventResponse {
    return {};
  },

  toJSON(_: AttestationServiceRecordEventResponse): unknown {
    const obj: any = {};
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceRecordEventResponse>, I>>(
    base?: I,
  ): AttestationServiceRecordEventResponse {
    return AttestationServiceRecordEventResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceRecordEventResponse>, I>>(
    _: I,
  ): AttestationServiceRecordEventResponse {
    const message = createBaseAttestationServiceRecordEventResponse();
    return message;
  },
};

function createBaseWorkflowRunEvent(): WorkflowRunEvent {
  return {
    id: "",
    createdAt: undefined,
    source: 0,
    type: 0,
    key: "",
    status: 0,
    message: "",
    attestation: undefined,
    material: undefined,
    custom: undefined,
  };
}

export const WorkflowRunEvent = {
  encode(message: WorkflowRunEvent, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== "") {
      writer.uint32(10).string(message.id);
    }
    if (message.createdAt !== undefined) {
      Timestamp.encode(toTimestamp(message.createdAt), writer.uint32(18).fork()).ldelim();
    }
    if (message.source !== 0) {
      writer.uint32(24).int32(message.source);
    }
    if (message.type !== 0) {
      writer.uint32(32).int32(message.type);
    }
    if (message.key !== "") {
      writer.uint32(42).string(message.key);
    }
    if (message.status !== 0) {
      writer.uint32(48).int32(message.status);
    }
    if (message.message !== "") {
      writer.uint32(58).string(message.message);
    }
    if (message.attestation !== undefined) {
      WorkflowRunEvent_AttestationAttributes.encode(message.attestation, writer.uint32(82).fork()).ldelim();
    }
    if (message.material !== undefined) {
      WorkflowRunEvent_MaterialAttributes.encode(message.material, writer.uint32(90).fork()).ldelim();
    }
    if (message.custom !== undefined) {
      WorkflowRunEvent_CustomAttributes.encode(message.custom, writer.uint32(106).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent();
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

          message.createdAt = fromTimestamp(Timestamp.decode(reader, reader.uint32()));
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.source = reader.int32() as any;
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

          message.key = reader.string();
          continue;
        case 6:
          if (tag !== 48) {
            break;
          }

          message.status = reader.int32() as any;
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.message = reader.string();
          continue;
        case 10:
          if (tag !== 82) {
            break;
          }

          message.attestation = WorkflowRunEvent_AttestationAttributes.decode(reader, reader.uint32());
          continue;
        case 11:
          if (tag !== 90) {
            break;
          }

          message.material = WorkflowRunEvent_MaterialAttributes.decode(reader, reader.uint32());
          continue;
        case 13:
          if (tag !== 106) {
            break;
          }

          message.custom = WorkflowRunEvent_CustomAttributes.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent {
    return {
      id: isSet(object.id) ? String(object.id) : "",
      createdAt: isSet(object.createdAt) ? fromJsonTimestamp(object.createdAt) : undefined,
      source: isSet(object.source) ? workflowRunEvent_SourceFromJSON(object.source) : 0,
      type: isSet(object.type) ? workflowRunEvent_TypeFromJSON(object.type) : 0,
      key: isSet(object.key) ? String(object.key) : "",
      status: isSet(object.status) ? workflowRunEvent_StatusFromJSON(object.status) : 0,
      message: isSet(object.message) ? String(object.message) : "",
      attestation: isSet(object.attestation)
        ? WorkflowRunEvent_AttestationAttributes.fromJSON(object.attestation)
        : undefined,
      material: isSet(object.material) ? WorkflowRunEvent_MaterialAttributes.fromJSON(object.material) : undefined,
      custom: isSet(object.custom) ? WorkflowRunEvent_CustomAttributes.fromJSON(object.custom) : undefined,
    };
  },

  toJSON(message: WorkflowRunEvent): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.createdAt !== undefined && (obj.createdAt = message.createdAt.toISOString());
    message.source !== undefined && (obj.source = workflowRunEvent_SourceToJSON(message.source));
    message.type !== undefined && (obj.type = workflowRunEvent_TypeToJSON(message.type));
    message.key !== undefined && (obj.key = message.key);
    message.status !== undefined && (obj.status = workflowRunEvent_StatusToJSON(message.status));
    message.message !== undefined && (obj.message = message.message);
    message.attestation !== undefined && (obj.attestation = message.attestation
      ? WorkflowRunEvent_AttestationAttributes.toJSON(message.attestation)
      : undefined);
    message.material !== undefined &&
      (obj.material = message.material ? WorkflowRunEvent_MaterialAttributes.toJSON(message.material) : undefined);
    message.custom !== undefined &&
      (obj.custom = message.custom ? WorkflowRunEvent_CustomAttributes.toJSON(message.custom) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent>, I>>(base?: I): WorkflowRunEvent {
    return WorkflowRunEvent.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent>, I>>(object: I): WorkflowRunEvent {
    const message = createBaseWorkflowRunEvent();
    message.id = object.id ?? "";
    message.createdAt = object.createdAt ?? undefined;
    message.source = object.source ?? 0;
    message.type = object.type ?? 0;
    message.key = object.key ?? "";
    message.status = object.status ?? 0;
    message.message = object.message ?? "";
    message.attestation = (object.attestation !== undefined && object.attestation !== null)
      ? WorkflowRunEvent_AttestationAttributes.fromPartial(object.attestation)
      : undefined;
    message.material = (object.material !== undefined && object.material !== null)
      ? WorkflowRunEvent_MaterialAttributes.fromPartial(object.material)
      : undefined;
    message.custom = (object.custom !== undefined && object.custom !== null)
      ? WorkflowRunEvent_CustomAttributes.fromPartial(object.custom)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunEvent_AttestationAttributes(): WorkflowRunEvent_AttestationAttributes {
  return {
    contractName: "",
    contractRevision: 0,
    runnerType: "",
    remoteState: false,
    cliVersion: "",
    attestationDigest: "",
    policies: undefined,
    expectedMaterials: [],
  };
}

export const WorkflowRunEvent_AttestationAttributes = {
  encode(message: WorkflowRunEvent_AttestationAttributes, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.contractName !== "") {
      writer.uint32(10).string(message.contractName);
    }
    if (message.contractRevision !== 0) {
      writer.uint32(16).int32(message.contractRevision);
    }
    if (message.runnerType !== "") {
      writer.uint32(26).string(message.runnerType);
    }
    if (message.remoteState === true) {
      writer.uint32(32).bool(message.remoteState);
    }
    if (message.cliVersion !== "") {
      writer.uint32(42).string(message.cliVersion);
    }
    if (message.attestationDigest !== "") {
      writer.uint32(50).string(message.attestationDigest);
    }
    if (message.policies !== undefined) {
      WorkflowRunEvent_PolicyCounts.encode(message.policies, writer.uint32(58).fork()).ldelim();
    }
    for (const v of message.expectedMaterials) {
      WorkflowRunEvent_ExpectedMaterial.encode(v!, writer.uint32(66).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent_AttestationAttributes {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent_AttestationAttributes();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.contractName = reader.string();
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.contractRevision = reader.int32();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.runnerType = reader.string();
          continue;
        case 4:
          if (tag !== 32) {
            break;
          }

          message.remoteState = reader.bool();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.cliVersion = reader.string();
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.attestationDigest = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.policies = WorkflowRunEvent_PolicyCounts.decode(reader, reader.uint32());
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.expectedMaterials.push(WorkflowRunEvent_ExpectedMaterial.decode(reader, reader.uint32()));
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent_AttestationAttributes {
    return {
      contractName: isSet(object.contractName) ? String(object.contractName) : "",
      contractRevision: isSet(object.contractRevision) ? Number(object.contractRevision) : 0,
      runnerType: isSet(object.runnerType) ? String(object.runnerType) : "",
      remoteState: isSet(object.remoteState) ? Boolean(object.remoteState) : false,
      cliVersion: isSet(object.cliVersion) ? String(object.cliVersion) : "",
      attestationDigest: isSet(object.attestationDigest) ? String(object.attestationDigest) : "",
      policies: isSet(object.policies) ? WorkflowRunEvent_PolicyCounts.fromJSON(object.policies) : undefined,
      expectedMaterials: Array.isArray(object?.expectedMaterials)
        ? object.expectedMaterials.map((e: any) => WorkflowRunEvent_ExpectedMaterial.fromJSON(e))
        : [],
    };
  },

  toJSON(message: WorkflowRunEvent_AttestationAttributes): unknown {
    const obj: any = {};
    message.contractName !== undefined && (obj.contractName = message.contractName);
    message.contractRevision !== undefined && (obj.contractRevision = Math.round(message.contractRevision));
    message.runnerType !== undefined && (obj.runnerType = message.runnerType);
    message.remoteState !== undefined && (obj.remoteState = message.remoteState);
    message.cliVersion !== undefined && (obj.cliVersion = message.cliVersion);
    message.attestationDigest !== undefined && (obj.attestationDigest = message.attestationDigest);
    message.policies !== undefined &&
      (obj.policies = message.policies ? WorkflowRunEvent_PolicyCounts.toJSON(message.policies) : undefined);
    if (message.expectedMaterials) {
      obj.expectedMaterials = message.expectedMaterials.map((e) =>
        e ? WorkflowRunEvent_ExpectedMaterial.toJSON(e) : undefined
      );
    } else {
      obj.expectedMaterials = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent_AttestationAttributes>, I>>(
    base?: I,
  ): WorkflowRunEvent_AttestationAttributes {
    return WorkflowRunEvent_AttestationAttributes.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent_AttestationAttributes>, I>>(
    object: I,
  ): WorkflowRunEvent_AttestationAttributes {
    const message = createBaseWorkflowRunEvent_AttestationAttributes();
    message.contractName = object.contractName ?? "";
    message.contractRevision = object.contractRevision ?? 0;
    message.runnerType = object.runnerType ?? "";
    message.remoteState = object.remoteState ?? false;
    message.cliVersion = object.cliVersion ?? "";
    message.attestationDigest = object.attestationDigest ?? "";
    message.policies = (object.policies !== undefined && object.policies !== null)
      ? WorkflowRunEvent_PolicyCounts.fromPartial(object.policies)
      : undefined;
    message.expectedMaterials =
      object.expectedMaterials?.map((e) => WorkflowRunEvent_ExpectedMaterial.fromPartial(e)) || [];
    return message;
  },
};

function createBaseWorkflowRunEvent_ExpectedMaterial(): WorkflowRunEvent_ExpectedMaterial {
  return { name: "", materialType: "", optional: false, group: "" };
}

export const WorkflowRunEvent_ExpectedMaterial = {
  encode(message: WorkflowRunEvent_ExpectedMaterial, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.materialType !== "") {
      writer.uint32(18).string(message.materialType);
    }
    if (message.optional === true) {
      writer.uint32(24).bool(message.optional);
    }
    if (message.group !== "") {
      writer.uint32(34).string(message.group);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent_ExpectedMaterial {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent_ExpectedMaterial();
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

          message.materialType = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.optional = reader.bool();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.group = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent_ExpectedMaterial {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      materialType: isSet(object.materialType) ? String(object.materialType) : "",
      optional: isSet(object.optional) ? Boolean(object.optional) : false,
      group: isSet(object.group) ? String(object.group) : "",
    };
  },

  toJSON(message: WorkflowRunEvent_ExpectedMaterial): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.materialType !== undefined && (obj.materialType = message.materialType);
    message.optional !== undefined && (obj.optional = message.optional);
    message.group !== undefined && (obj.group = message.group);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent_ExpectedMaterial>, I>>(
    base?: I,
  ): WorkflowRunEvent_ExpectedMaterial {
    return WorkflowRunEvent_ExpectedMaterial.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent_ExpectedMaterial>, I>>(
    object: I,
  ): WorkflowRunEvent_ExpectedMaterial {
    const message = createBaseWorkflowRunEvent_ExpectedMaterial();
    message.name = object.name ?? "";
    message.materialType = object.materialType ?? "";
    message.optional = object.optional ?? false;
    message.group = object.group ?? "";
    return message;
  },
};

function createBaseWorkflowRunEvent_MaterialAttributes(): WorkflowRunEvent_MaterialAttributes {
  return {
    name: "",
    materialType: "",
    value: "",
    digest: "",
    inContract: false,
    addedByCollector: false,
    policies: undefined,
    step: "",
  };
}

export const WorkflowRunEvent_MaterialAttributes = {
  encode(message: WorkflowRunEvent_MaterialAttributes, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.materialType !== "") {
      writer.uint32(18).string(message.materialType);
    }
    if (message.value !== "") {
      writer.uint32(26).string(message.value);
    }
    if (message.digest !== "") {
      writer.uint32(34).string(message.digest);
    }
    if (message.inContract === true) {
      writer.uint32(40).bool(message.inContract);
    }
    if (message.addedByCollector === true) {
      writer.uint32(48).bool(message.addedByCollector);
    }
    if (message.policies !== undefined) {
      WorkflowRunEvent_PolicyCounts.encode(message.policies, writer.uint32(58).fork()).ldelim();
    }
    if (message.step !== "") {
      writer.uint32(66).string(message.step);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent_MaterialAttributes {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent_MaterialAttributes();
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

          message.materialType = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.value = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.digest = reader.string();
          continue;
        case 5:
          if (tag !== 40) {
            break;
          }

          message.inContract = reader.bool();
          continue;
        case 6:
          if (tag !== 48) {
            break;
          }

          message.addedByCollector = reader.bool();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.policies = WorkflowRunEvent_PolicyCounts.decode(reader, reader.uint32());
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.step = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent_MaterialAttributes {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      materialType: isSet(object.materialType) ? String(object.materialType) : "",
      value: isSet(object.value) ? String(object.value) : "",
      digest: isSet(object.digest) ? String(object.digest) : "",
      inContract: isSet(object.inContract) ? Boolean(object.inContract) : false,
      addedByCollector: isSet(object.addedByCollector) ? Boolean(object.addedByCollector) : false,
      policies: isSet(object.policies) ? WorkflowRunEvent_PolicyCounts.fromJSON(object.policies) : undefined,
      step: isSet(object.step) ? String(object.step) : "",
    };
  },

  toJSON(message: WorkflowRunEvent_MaterialAttributes): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.materialType !== undefined && (obj.materialType = message.materialType);
    message.value !== undefined && (obj.value = message.value);
    message.digest !== undefined && (obj.digest = message.digest);
    message.inContract !== undefined && (obj.inContract = message.inContract);
    message.addedByCollector !== undefined && (obj.addedByCollector = message.addedByCollector);
    message.policies !== undefined &&
      (obj.policies = message.policies ? WorkflowRunEvent_PolicyCounts.toJSON(message.policies) : undefined);
    message.step !== undefined && (obj.step = message.step);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent_MaterialAttributes>, I>>(
    base?: I,
  ): WorkflowRunEvent_MaterialAttributes {
    return WorkflowRunEvent_MaterialAttributes.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent_MaterialAttributes>, I>>(
    object: I,
  ): WorkflowRunEvent_MaterialAttributes {
    const message = createBaseWorkflowRunEvent_MaterialAttributes();
    message.name = object.name ?? "";
    message.materialType = object.materialType ?? "";
    message.value = object.value ?? "";
    message.digest = object.digest ?? "";
    message.inContract = object.inContract ?? false;
    message.addedByCollector = object.addedByCollector ?? false;
    message.policies = (object.policies !== undefined && object.policies !== null)
      ? WorkflowRunEvent_PolicyCounts.fromPartial(object.policies)
      : undefined;
    message.step = object.step ?? "";
    return message;
  },
};

function createBaseWorkflowRunEvent_CustomAttributes(): WorkflowRunEvent_CustomAttributes {
  return { progress: undefined };
}

export const WorkflowRunEvent_CustomAttributes = {
  encode(message: WorkflowRunEvent_CustomAttributes, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.progress !== undefined) {
      WorkflowRunEvent_Progress.encode(message.progress, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent_CustomAttributes {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent_CustomAttributes();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.progress = WorkflowRunEvent_Progress.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent_CustomAttributes {
    return { progress: isSet(object.progress) ? WorkflowRunEvent_Progress.fromJSON(object.progress) : undefined };
  },

  toJSON(message: WorkflowRunEvent_CustomAttributes): unknown {
    const obj: any = {};
    message.progress !== undefined &&
      (obj.progress = message.progress ? WorkflowRunEvent_Progress.toJSON(message.progress) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent_CustomAttributes>, I>>(
    base?: I,
  ): WorkflowRunEvent_CustomAttributes {
    return WorkflowRunEvent_CustomAttributes.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent_CustomAttributes>, I>>(
    object: I,
  ): WorkflowRunEvent_CustomAttributes {
    const message = createBaseWorkflowRunEvent_CustomAttributes();
    message.progress = (object.progress !== undefined && object.progress !== null)
      ? WorkflowRunEvent_Progress.fromPartial(object.progress)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunEvent_Progress(): WorkflowRunEvent_Progress {
  return { current: 0, total: 0 };
}

export const WorkflowRunEvent_Progress = {
  encode(message: WorkflowRunEvent_Progress, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.current !== 0) {
      writer.uint32(8).int64(message.current);
    }
    if (message.total !== 0) {
      writer.uint32(16).int64(message.total);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent_Progress {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent_Progress();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.current = longToNumber(reader.int64() as Long);
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.total = longToNumber(reader.int64() as Long);
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent_Progress {
    return {
      current: isSet(object.current) ? Number(object.current) : 0,
      total: isSet(object.total) ? Number(object.total) : 0,
    };
  },

  toJSON(message: WorkflowRunEvent_Progress): unknown {
    const obj: any = {};
    message.current !== undefined && (obj.current = Math.round(message.current));
    message.total !== undefined && (obj.total = Math.round(message.total));
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent_Progress>, I>>(base?: I): WorkflowRunEvent_Progress {
    return WorkflowRunEvent_Progress.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent_Progress>, I>>(object: I): WorkflowRunEvent_Progress {
    const message = createBaseWorkflowRunEvent_Progress();
    message.current = object.current ?? 0;
    message.total = object.total ?? 0;
    return message;
  },
};

function createBaseWorkflowRunEvent_PolicyCounts(): WorkflowRunEvent_PolicyCounts {
  return { evaluated: 0, passed: 0, violated: 0, skipped: 0, violatedPolicies: [] };
}

export const WorkflowRunEvent_PolicyCounts = {
  encode(message: WorkflowRunEvent_PolicyCounts, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.evaluated !== 0) {
      writer.uint32(8).int32(message.evaluated);
    }
    if (message.passed !== 0) {
      writer.uint32(16).int32(message.passed);
    }
    if (message.violated !== 0) {
      writer.uint32(24).int32(message.violated);
    }
    if (message.skipped !== 0) {
      writer.uint32(32).int32(message.skipped);
    }
    for (const v of message.violatedPolicies) {
      writer.uint32(42).string(v!);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunEvent_PolicyCounts {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunEvent_PolicyCounts();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.evaluated = reader.int32();
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.passed = reader.int32();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.violated = reader.int32();
          continue;
        case 4:
          if (tag !== 32) {
            break;
          }

          message.skipped = reader.int32();
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.violatedPolicies.push(reader.string());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunEvent_PolicyCounts {
    return {
      evaluated: isSet(object.evaluated) ? Number(object.evaluated) : 0,
      passed: isSet(object.passed) ? Number(object.passed) : 0,
      violated: isSet(object.violated) ? Number(object.violated) : 0,
      skipped: isSet(object.skipped) ? Number(object.skipped) : 0,
      violatedPolicies: Array.isArray(object?.violatedPolicies)
        ? object.violatedPolicies.map((e: any) => String(e))
        : [],
    };
  },

  toJSON(message: WorkflowRunEvent_PolicyCounts): unknown {
    const obj: any = {};
    message.evaluated !== undefined && (obj.evaluated = Math.round(message.evaluated));
    message.passed !== undefined && (obj.passed = Math.round(message.passed));
    message.violated !== undefined && (obj.violated = Math.round(message.violated));
    message.skipped !== undefined && (obj.skipped = Math.round(message.skipped));
    if (message.violatedPolicies) {
      obj.violatedPolicies = message.violatedPolicies.map((e) => e);
    } else {
      obj.violatedPolicies = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunEvent_PolicyCounts>, I>>(base?: I): WorkflowRunEvent_PolicyCounts {
    return WorkflowRunEvent_PolicyCounts.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunEvent_PolicyCounts>, I>>(
    object: I,
  ): WorkflowRunEvent_PolicyCounts {
    const message = createBaseWorkflowRunEvent_PolicyCounts();
    message.evaluated = object.evaluated ?? 0;
    message.passed = object.passed ?? 0;
    message.violated = object.violated ?? 0;
    message.skipped = object.skipped ?? 0;
    message.violatedPolicies = object.violatedPolicies?.map((e) => e) || [];
    return message;
  },
};

function createBaseWorkflowRunServiceListRequest(): WorkflowRunServiceListRequest {
  return {
    workflowName: "",
    projectName: "",
    status: 0,
    projectVersion: "",
    projectVersionName: "",
    policyViolations: 0,
    policyStatus: 0,
    policyGates: 0,
    pagination: undefined,
  };
}

export const WorkflowRunServiceListRequest = {
  encode(message: WorkflowRunServiceListRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowName !== "") {
      writer.uint32(10).string(message.workflowName);
    }
    if (message.projectName !== "") {
      writer.uint32(34).string(message.projectName);
    }
    if (message.status !== 0) {
      writer.uint32(24).int32(message.status);
    }
    if (message.projectVersion !== "") {
      writer.uint32(42).string(message.projectVersion);
    }
    if (message.projectVersionName !== "") {
      writer.uint32(74).string(message.projectVersionName);
    }
    if (message.policyViolations !== 0) {
      writer.uint32(48).int32(message.policyViolations);
    }
    if (message.policyStatus !== 0) {
      writer.uint32(56).int32(message.policyStatus);
    }
    if (message.policyGates !== 0) {
      writer.uint32(64).int32(message.policyGates);
    }
    if (message.pagination !== undefined) {
      CursorPaginationRequest.encode(message.pagination, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceListRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceListRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowName = reader.string();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.projectName = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.status = reader.int32() as any;
          continue;
        case 5:
          if (tag !== 42) {
            break;
          }

          message.projectVersion = reader.string();
          continue;
        case 9:
          if (tag !== 74) {
            break;
          }

          message.projectVersionName = reader.string();
          continue;
        case 6:
          if (tag !== 48) {
            break;
          }

          message.policyViolations = reader.int32() as any;
          continue;
        case 7:
          if (tag !== 56) {
            break;
          }

          message.policyStatus = reader.int32() as any;
          continue;
        case 8:
          if (tag !== 64) {
            break;
          }

          message.policyGates = reader.int32() as any;
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.pagination = CursorPaginationRequest.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceListRequest {
    return {
      workflowName: isSet(object.workflowName) ? String(object.workflowName) : "",
      projectName: isSet(object.projectName) ? String(object.projectName) : "",
      status: isSet(object.status) ? runStatusFromJSON(object.status) : 0,
      projectVersion: isSet(object.projectVersion) ? String(object.projectVersion) : "",
      projectVersionName: isSet(object.projectVersionName) ? String(object.projectVersionName) : "",
      policyViolations: isSet(object.policyViolations) ? policyViolationsFilterFromJSON(object.policyViolations) : 0,
      policyStatus: isSet(object.policyStatus) ? policyStatusFilterFromJSON(object.policyStatus) : 0,
      policyGates: isSet(object.policyGates) ? policyGatesFilterFromJSON(object.policyGates) : 0,
      pagination: isSet(object.pagination) ? CursorPaginationRequest.fromJSON(object.pagination) : undefined,
    };
  },

  toJSON(message: WorkflowRunServiceListRequest): unknown {
    const obj: any = {};
    message.workflowName !== undefined && (obj.workflowName = message.workflowName);
    message.projectName !== undefined && (obj.projectName = message.projectName);
    message.status !== undefined && (obj.status = runStatusToJSON(message.status));
    message.projectVersion !== undefined && (obj.projectVersion = message.projectVersion);
    message.projectVersionName !== undefined && (obj.projectVersionName = message.projectVersionName);
    message.policyViolations !== undefined &&
      (obj.policyViolations = policyViolationsFilterToJSON(message.policyViolations));
    message.policyStatus !== undefined && (obj.policyStatus = policyStatusFilterToJSON(message.policyStatus));
    message.policyGates !== undefined && (obj.policyGates = policyGatesFilterToJSON(message.policyGates));
    message.pagination !== undefined &&
      (obj.pagination = message.pagination ? CursorPaginationRequest.toJSON(message.pagination) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceListRequest>, I>>(base?: I): WorkflowRunServiceListRequest {
    return WorkflowRunServiceListRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceListRequest>, I>>(
    object: I,
  ): WorkflowRunServiceListRequest {
    const message = createBaseWorkflowRunServiceListRequest();
    message.workflowName = object.workflowName ?? "";
    message.projectName = object.projectName ?? "";
    message.status = object.status ?? 0;
    message.projectVersion = object.projectVersion ?? "";
    message.projectVersionName = object.projectVersionName ?? "";
    message.policyViolations = object.policyViolations ?? 0;
    message.policyStatus = object.policyStatus ?? 0;
    message.policyGates = object.policyGates ?? 0;
    message.pagination = (object.pagination !== undefined && object.pagination !== null)
      ? CursorPaginationRequest.fromPartial(object.pagination)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunServiceListResponse(): WorkflowRunServiceListResponse {
  return { result: [], pagination: undefined };
}

export const WorkflowRunServiceListResponse = {
  encode(message: WorkflowRunServiceListResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    for (const v of message.result) {
      WorkflowRunItem.encode(v!, writer.uint32(10).fork()).ldelim();
    }
    if (message.pagination !== undefined) {
      CursorPaginationResponse.encode(message.pagination, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceListResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceListResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result.push(WorkflowRunItem.decode(reader, reader.uint32()));
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.pagination = CursorPaginationResponse.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceListResponse {
    return {
      result: Array.isArray(object?.result) ? object.result.map((e: any) => WorkflowRunItem.fromJSON(e)) : [],
      pagination: isSet(object.pagination) ? CursorPaginationResponse.fromJSON(object.pagination) : undefined,
    };
  },

  toJSON(message: WorkflowRunServiceListResponse): unknown {
    const obj: any = {};
    if (message.result) {
      obj.result = message.result.map((e) => e ? WorkflowRunItem.toJSON(e) : undefined);
    } else {
      obj.result = [];
    }
    message.pagination !== undefined &&
      (obj.pagination = message.pagination ? CursorPaginationResponse.toJSON(message.pagination) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceListResponse>, I>>(base?: I): WorkflowRunServiceListResponse {
    return WorkflowRunServiceListResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceListResponse>, I>>(
    object: I,
  ): WorkflowRunServiceListResponse {
    const message = createBaseWorkflowRunServiceListResponse();
    message.result = object.result?.map((e) => WorkflowRunItem.fromPartial(e)) || [];
    message.pagination = (object.pagination !== undefined && object.pagination !== null)
      ? CursorPaginationResponse.fromPartial(object.pagination)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunServiceViewRequest(): WorkflowRunServiceViewRequest {
  return { id: undefined, digest: undefined, verify: false };
}

export const WorkflowRunServiceViewRequest = {
  encode(message: WorkflowRunServiceViewRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.id !== undefined) {
      writer.uint32(10).string(message.id);
    }
    if (message.digest !== undefined) {
      writer.uint32(18).string(message.digest);
    }
    if (message.verify === true) {
      writer.uint32(24).bool(message.verify);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceViewRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceViewRequest();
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

          message.digest = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.verify = reader.bool();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceViewRequest {
    return {
      id: isSet(object.id) ? String(object.id) : undefined,
      digest: isSet(object.digest) ? String(object.digest) : undefined,
      verify: isSet(object.verify) ? Boolean(object.verify) : false,
    };
  },

  toJSON(message: WorkflowRunServiceViewRequest): unknown {
    const obj: any = {};
    message.id !== undefined && (obj.id = message.id);
    message.digest !== undefined && (obj.digest = message.digest);
    message.verify !== undefined && (obj.verify = message.verify);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceViewRequest>, I>>(base?: I): WorkflowRunServiceViewRequest {
    return WorkflowRunServiceViewRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceViewRequest>, I>>(
    object: I,
  ): WorkflowRunServiceViewRequest {
    const message = createBaseWorkflowRunServiceViewRequest();
    message.id = object.id ?? undefined;
    message.digest = object.digest ?? undefined;
    message.verify = object.verify ?? false;
    return message;
  },
};

function createBaseWorkflowRunServiceGetProgressRequest(): WorkflowRunServiceGetProgressRequest {
  return { workflowRunId: "" };
}

export const WorkflowRunServiceGetProgressRequest = {
  encode(message: WorkflowRunServiceGetProgressRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowRunId !== "") {
      writer.uint32(10).string(message.workflowRunId);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceGetProgressRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceGetProgressRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowRunId = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceGetProgressRequest {
    return { workflowRunId: isSet(object.workflowRunId) ? String(object.workflowRunId) : "" };
  },

  toJSON(message: WorkflowRunServiceGetProgressRequest): unknown {
    const obj: any = {};
    message.workflowRunId !== undefined && (obj.workflowRunId = message.workflowRunId);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceGetProgressRequest>, I>>(
    base?: I,
  ): WorkflowRunServiceGetProgressRequest {
    return WorkflowRunServiceGetProgressRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceGetProgressRequest>, I>>(
    object: I,
  ): WorkflowRunServiceGetProgressRequest {
    const message = createBaseWorkflowRunServiceGetProgressRequest();
    message.workflowRunId = object.workflowRunId ?? "";
    return message;
  },
};

function createBaseWorkflowRunServiceGetProgressResponse(): WorkflowRunServiceGetProgressResponse {
  return { progress: undefined, events: [] };
}

export const WorkflowRunServiceGetProgressResponse = {
  encode(message: WorkflowRunServiceGetProgressResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.progress !== undefined) {
      WorkflowRunProgress.encode(message.progress, writer.uint32(10).fork()).ldelim();
    }
    for (const v of message.events) {
      WorkflowRunEvent.encode(v!, writer.uint32(18).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceGetProgressResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceGetProgressResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.progress = WorkflowRunProgress.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.events.push(WorkflowRunEvent.decode(reader, reader.uint32()));
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceGetProgressResponse {
    return {
      progress: isSet(object.progress) ? WorkflowRunProgress.fromJSON(object.progress) : undefined,
      events: Array.isArray(object?.events) ? object.events.map((e: any) => WorkflowRunEvent.fromJSON(e)) : [],
    };
  },

  toJSON(message: WorkflowRunServiceGetProgressResponse): unknown {
    const obj: any = {};
    message.progress !== undefined &&
      (obj.progress = message.progress ? WorkflowRunProgress.toJSON(message.progress) : undefined);
    if (message.events) {
      obj.events = message.events.map((e) => e ? WorkflowRunEvent.toJSON(e) : undefined);
    } else {
      obj.events = [];
    }
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceGetProgressResponse>, I>>(
    base?: I,
  ): WorkflowRunServiceGetProgressResponse {
    return WorkflowRunServiceGetProgressResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceGetProgressResponse>, I>>(
    object: I,
  ): WorkflowRunServiceGetProgressResponse {
    const message = createBaseWorkflowRunServiceGetProgressResponse();
    message.progress = (object.progress !== undefined && object.progress !== null)
      ? WorkflowRunProgress.fromPartial(object.progress)
      : undefined;
    message.events = object.events?.map((e) => WorkflowRunEvent.fromPartial(e)) || [];
    return message;
  },
};

function createBaseWorkflowRunProgress(): WorkflowRunProgress {
  return { materials: [], requiredTotal: 0, requiredProvided: 0, attestationPolicies: undefined };
}

export const WorkflowRunProgress = {
  encode(message: WorkflowRunProgress, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    for (const v of message.materials) {
      WorkflowRunProgress_Material.encode(v!, writer.uint32(10).fork()).ldelim();
    }
    if (message.requiredTotal !== 0) {
      writer.uint32(16).int32(message.requiredTotal);
    }
    if (message.requiredProvided !== 0) {
      writer.uint32(24).int32(message.requiredProvided);
    }
    if (message.attestationPolicies !== undefined) {
      WorkflowRunEvent_PolicyCounts.encode(message.attestationPolicies, writer.uint32(34).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunProgress {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunProgress();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.materials.push(WorkflowRunProgress_Material.decode(reader, reader.uint32()));
          continue;
        case 2:
          if (tag !== 16) {
            break;
          }

          message.requiredTotal = reader.int32();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.requiredProvided = reader.int32();
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.attestationPolicies = WorkflowRunEvent_PolicyCounts.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunProgress {
    return {
      materials: Array.isArray(object?.materials)
        ? object.materials.map((e: any) => WorkflowRunProgress_Material.fromJSON(e))
        : [],
      requiredTotal: isSet(object.requiredTotal) ? Number(object.requiredTotal) : 0,
      requiredProvided: isSet(object.requiredProvided) ? Number(object.requiredProvided) : 0,
      attestationPolicies: isSet(object.attestationPolicies)
        ? WorkflowRunEvent_PolicyCounts.fromJSON(object.attestationPolicies)
        : undefined,
    };
  },

  toJSON(message: WorkflowRunProgress): unknown {
    const obj: any = {};
    if (message.materials) {
      obj.materials = message.materials.map((e) => e ? WorkflowRunProgress_Material.toJSON(e) : undefined);
    } else {
      obj.materials = [];
    }
    message.requiredTotal !== undefined && (obj.requiredTotal = Math.round(message.requiredTotal));
    message.requiredProvided !== undefined && (obj.requiredProvided = Math.round(message.requiredProvided));
    message.attestationPolicies !== undefined && (obj.attestationPolicies = message.attestationPolicies
      ? WorkflowRunEvent_PolicyCounts.toJSON(message.attestationPolicies)
      : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunProgress>, I>>(base?: I): WorkflowRunProgress {
    return WorkflowRunProgress.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunProgress>, I>>(object: I): WorkflowRunProgress {
    const message = createBaseWorkflowRunProgress();
    message.materials = object.materials?.map((e) => WorkflowRunProgress_Material.fromPartial(e)) || [];
    message.requiredTotal = object.requiredTotal ?? 0;
    message.requiredProvided = object.requiredProvided ?? 0;
    message.attestationPolicies = (object.attestationPolicies !== undefined && object.attestationPolicies !== null)
      ? WorkflowRunEvent_PolicyCounts.fromPartial(object.attestationPolicies)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunProgress_Material(): WorkflowRunProgress_Material {
  return {
    name: "",
    materialType: "",
    requirement: 0,
    group: "",
    status: 0,
    value: "",
    policies: undefined,
    lastError: "",
    failedAttempts: 0,
  };
}

export const WorkflowRunProgress_Material = {
  encode(message: WorkflowRunProgress_Material, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.name !== "") {
      writer.uint32(10).string(message.name);
    }
    if (message.materialType !== "") {
      writer.uint32(18).string(message.materialType);
    }
    if (message.requirement !== 0) {
      writer.uint32(24).int32(message.requirement);
    }
    if (message.group !== "") {
      writer.uint32(34).string(message.group);
    }
    if (message.status !== 0) {
      writer.uint32(40).int32(message.status);
    }
    if (message.value !== "") {
      writer.uint32(50).string(message.value);
    }
    if (message.policies !== undefined) {
      WorkflowRunEvent_PolicyCounts.encode(message.policies, writer.uint32(58).fork()).ldelim();
    }
    if (message.lastError !== "") {
      writer.uint32(66).string(message.lastError);
    }
    if (message.failedAttempts !== 0) {
      writer.uint32(72).int32(message.failedAttempts);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunProgress_Material {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunProgress_Material();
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

          message.materialType = reader.string();
          continue;
        case 3:
          if (tag !== 24) {
            break;
          }

          message.requirement = reader.int32() as any;
          continue;
        case 4:
          if (tag !== 34) {
            break;
          }

          message.group = reader.string();
          continue;
        case 5:
          if (tag !== 40) {
            break;
          }

          message.status = reader.int32() as any;
          continue;
        case 6:
          if (tag !== 50) {
            break;
          }

          message.value = reader.string();
          continue;
        case 7:
          if (tag !== 58) {
            break;
          }

          message.policies = WorkflowRunEvent_PolicyCounts.decode(reader, reader.uint32());
          continue;
        case 8:
          if (tag !== 66) {
            break;
          }

          message.lastError = reader.string();
          continue;
        case 9:
          if (tag !== 72) {
            break;
          }

          message.failedAttempts = reader.int32();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunProgress_Material {
    return {
      name: isSet(object.name) ? String(object.name) : "",
      materialType: isSet(object.materialType) ? String(object.materialType) : "",
      requirement: isSet(object.requirement) ? workflowRunProgress_RequirementFromJSON(object.requirement) : 0,
      group: isSet(object.group) ? String(object.group) : "",
      status: isSet(object.status) ? workflowRunProgress_StatusFromJSON(object.status) : 0,
      value: isSet(object.value) ? String(object.value) : "",
      policies: isSet(object.policies) ? WorkflowRunEvent_PolicyCounts.fromJSON(object.policies) : undefined,
      lastError: isSet(object.lastError) ? String(object.lastError) : "",
      failedAttempts: isSet(object.failedAttempts) ? Number(object.failedAttempts) : 0,
    };
  },

  toJSON(message: WorkflowRunProgress_Material): unknown {
    const obj: any = {};
    message.name !== undefined && (obj.name = message.name);
    message.materialType !== undefined && (obj.materialType = message.materialType);
    message.requirement !== undefined && (obj.requirement = workflowRunProgress_RequirementToJSON(message.requirement));
    message.group !== undefined && (obj.group = message.group);
    message.status !== undefined && (obj.status = workflowRunProgress_StatusToJSON(message.status));
    message.value !== undefined && (obj.value = message.value);
    message.policies !== undefined &&
      (obj.policies = message.policies ? WorkflowRunEvent_PolicyCounts.toJSON(message.policies) : undefined);
    message.lastError !== undefined && (obj.lastError = message.lastError);
    message.failedAttempts !== undefined && (obj.failedAttempts = Math.round(message.failedAttempts));
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunProgress_Material>, I>>(base?: I): WorkflowRunProgress_Material {
    return WorkflowRunProgress_Material.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunProgress_Material>, I>>(object: I): WorkflowRunProgress_Material {
    const message = createBaseWorkflowRunProgress_Material();
    message.name = object.name ?? "";
    message.materialType = object.materialType ?? "";
    message.requirement = object.requirement ?? 0;
    message.group = object.group ?? "";
    message.status = object.status ?? 0;
    message.value = object.value ?? "";
    message.policies = (object.policies !== undefined && object.policies !== null)
      ? WorkflowRunEvent_PolicyCounts.fromPartial(object.policies)
      : undefined;
    message.lastError = object.lastError ?? "";
    message.failedAttempts = object.failedAttempts ?? 0;
    return message;
  },
};

function createBaseWorkflowRunServiceViewResponse(): WorkflowRunServiceViewResponse {
  return { result: undefined };
}

export const WorkflowRunServiceViewResponse = {
  encode(message: WorkflowRunServiceViewResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.result !== undefined) {
      WorkflowRunServiceViewResponse_Result.encode(message.result, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceViewResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceViewResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result = WorkflowRunServiceViewResponse_Result.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceViewResponse {
    return { result: isSet(object.result) ? WorkflowRunServiceViewResponse_Result.fromJSON(object.result) : undefined };
  },

  toJSON(message: WorkflowRunServiceViewResponse): unknown {
    const obj: any = {};
    message.result !== undefined &&
      (obj.result = message.result ? WorkflowRunServiceViewResponse_Result.toJSON(message.result) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceViewResponse>, I>>(base?: I): WorkflowRunServiceViewResponse {
    return WorkflowRunServiceViewResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceViewResponse>, I>>(
    object: I,
  ): WorkflowRunServiceViewResponse {
    const message = createBaseWorkflowRunServiceViewResponse();
    message.result = (object.result !== undefined && object.result !== null)
      ? WorkflowRunServiceViewResponse_Result.fromPartial(object.result)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunServiceViewResponse_Result(): WorkflowRunServiceViewResponse_Result {
  return { orgName: "", workflowRun: undefined, attestation: undefined, verification: undefined };
}

export const WorkflowRunServiceViewResponse_Result = {
  encode(message: WorkflowRunServiceViewResponse_Result, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.orgName !== "") {
      writer.uint32(42).string(message.orgName);
    }
    if (message.workflowRun !== undefined) {
      WorkflowRunItem.encode(message.workflowRun, writer.uint32(10).fork()).ldelim();
    }
    if (message.attestation !== undefined) {
      AttestationItem.encode(message.attestation, writer.uint32(18).fork()).ldelim();
    }
    if (message.verification !== undefined) {
      WorkflowRunServiceViewResponse_VerificationResult.encode(message.verification, writer.uint32(26).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceViewResponse_Result {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceViewResponse_Result();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 5:
          if (tag !== 42) {
            break;
          }

          message.orgName = reader.string();
          continue;
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowRun = WorkflowRunItem.decode(reader, reader.uint32());
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.attestation = AttestationItem.decode(reader, reader.uint32());
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.verification = WorkflowRunServiceViewResponse_VerificationResult.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceViewResponse_Result {
    return {
      orgName: isSet(object.orgName) ? String(object.orgName) : "",
      workflowRun: isSet(object.workflowRun) ? WorkflowRunItem.fromJSON(object.workflowRun) : undefined,
      attestation: isSet(object.attestation) ? AttestationItem.fromJSON(object.attestation) : undefined,
      verification: isSet(object.verification)
        ? WorkflowRunServiceViewResponse_VerificationResult.fromJSON(object.verification)
        : undefined,
    };
  },

  toJSON(message: WorkflowRunServiceViewResponse_Result): unknown {
    const obj: any = {};
    message.orgName !== undefined && (obj.orgName = message.orgName);
    message.workflowRun !== undefined &&
      (obj.workflowRun = message.workflowRun ? WorkflowRunItem.toJSON(message.workflowRun) : undefined);
    message.attestation !== undefined &&
      (obj.attestation = message.attestation ? AttestationItem.toJSON(message.attestation) : undefined);
    message.verification !== undefined && (obj.verification = message.verification
      ? WorkflowRunServiceViewResponse_VerificationResult.toJSON(message.verification)
      : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceViewResponse_Result>, I>>(
    base?: I,
  ): WorkflowRunServiceViewResponse_Result {
    return WorkflowRunServiceViewResponse_Result.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceViewResponse_Result>, I>>(
    object: I,
  ): WorkflowRunServiceViewResponse_Result {
    const message = createBaseWorkflowRunServiceViewResponse_Result();
    message.orgName = object.orgName ?? "";
    message.workflowRun = (object.workflowRun !== undefined && object.workflowRun !== null)
      ? WorkflowRunItem.fromPartial(object.workflowRun)
      : undefined;
    message.attestation = (object.attestation !== undefined && object.attestation !== null)
      ? AttestationItem.fromPartial(object.attestation)
      : undefined;
    message.verification = (object.verification !== undefined && object.verification !== null)
      ? WorkflowRunServiceViewResponse_VerificationResult.fromPartial(object.verification)
      : undefined;
    return message;
  },
};

function createBaseWorkflowRunServiceViewResponse_VerificationResult(): WorkflowRunServiceViewResponse_VerificationResult {
  return { verified: false, failureReason: "" };
}

export const WorkflowRunServiceViewResponse_VerificationResult = {
  encode(
    message: WorkflowRunServiceViewResponse_VerificationResult,
    writer: _m0.Writer = _m0.Writer.create(),
  ): _m0.Writer {
    if (message.verified === true) {
      writer.uint32(8).bool(message.verified);
    }
    if (message.failureReason !== "") {
      writer.uint32(18).string(message.failureReason);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): WorkflowRunServiceViewResponse_VerificationResult {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseWorkflowRunServiceViewResponse_VerificationResult();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 8) {
            break;
          }

          message.verified = reader.bool();
          continue;
        case 2:
          if (tag !== 18) {
            break;
          }

          message.failureReason = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): WorkflowRunServiceViewResponse_VerificationResult {
    return {
      verified: isSet(object.verified) ? Boolean(object.verified) : false,
      failureReason: isSet(object.failureReason) ? String(object.failureReason) : "",
    };
  },

  toJSON(message: WorkflowRunServiceViewResponse_VerificationResult): unknown {
    const obj: any = {};
    message.verified !== undefined && (obj.verified = message.verified);
    message.failureReason !== undefined && (obj.failureReason = message.failureReason);
    return obj;
  },

  create<I extends Exact<DeepPartial<WorkflowRunServiceViewResponse_VerificationResult>, I>>(
    base?: I,
  ): WorkflowRunServiceViewResponse_VerificationResult {
    return WorkflowRunServiceViewResponse_VerificationResult.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<WorkflowRunServiceViewResponse_VerificationResult>, I>>(
    object: I,
  ): WorkflowRunServiceViewResponse_VerificationResult {
    const message = createBaseWorkflowRunServiceViewResponse_VerificationResult();
    message.verified = object.verified ?? false;
    message.failureReason = object.failureReason ?? "";
    return message;
  },
};

function createBaseAttestationServiceGetUploadCredsRequest(): AttestationServiceGetUploadCredsRequest {
  return { workflowRunId: "" };
}

export const AttestationServiceGetUploadCredsRequest = {
  encode(message: AttestationServiceGetUploadCredsRequest, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.workflowRunId !== "") {
      writer.uint32(10).string(message.workflowRunId);
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetUploadCredsRequest {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetUploadCredsRequest();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.workflowRunId = reader.string();
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetUploadCredsRequest {
    return { workflowRunId: isSet(object.workflowRunId) ? String(object.workflowRunId) : "" };
  },

  toJSON(message: AttestationServiceGetUploadCredsRequest): unknown {
    const obj: any = {};
    message.workflowRunId !== undefined && (obj.workflowRunId = message.workflowRunId);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetUploadCredsRequest>, I>>(
    base?: I,
  ): AttestationServiceGetUploadCredsRequest {
    return AttestationServiceGetUploadCredsRequest.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetUploadCredsRequest>, I>>(
    object: I,
  ): AttestationServiceGetUploadCredsRequest {
    const message = createBaseAttestationServiceGetUploadCredsRequest();
    message.workflowRunId = object.workflowRunId ?? "";
    return message;
  },
};

function createBaseAttestationServiceGetUploadCredsResponse(): AttestationServiceGetUploadCredsResponse {
  return { result: undefined };
}

export const AttestationServiceGetUploadCredsResponse = {
  encode(message: AttestationServiceGetUploadCredsResponse, writer: _m0.Writer = _m0.Writer.create()): _m0.Writer {
    if (message.result !== undefined) {
      AttestationServiceGetUploadCredsResponse_Result.encode(message.result, writer.uint32(10).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetUploadCredsResponse {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetUploadCredsResponse();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 1:
          if (tag !== 10) {
            break;
          }

          message.result = AttestationServiceGetUploadCredsResponse_Result.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetUploadCredsResponse {
    return {
      result: isSet(object.result)
        ? AttestationServiceGetUploadCredsResponse_Result.fromJSON(object.result)
        : undefined,
    };
  },

  toJSON(message: AttestationServiceGetUploadCredsResponse): unknown {
    const obj: any = {};
    message.result !== undefined &&
      (obj.result = message.result
        ? AttestationServiceGetUploadCredsResponse_Result.toJSON(message.result)
        : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetUploadCredsResponse>, I>>(
    base?: I,
  ): AttestationServiceGetUploadCredsResponse {
    return AttestationServiceGetUploadCredsResponse.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetUploadCredsResponse>, I>>(
    object: I,
  ): AttestationServiceGetUploadCredsResponse {
    const message = createBaseAttestationServiceGetUploadCredsResponse();
    message.result = (object.result !== undefined && object.result !== null)
      ? AttestationServiceGetUploadCredsResponse_Result.fromPartial(object.result)
      : undefined;
    return message;
  },
};

function createBaseAttestationServiceGetUploadCredsResponse_Result(): AttestationServiceGetUploadCredsResponse_Result {
  return { token: "", backend: undefined };
}

export const AttestationServiceGetUploadCredsResponse_Result = {
  encode(
    message: AttestationServiceGetUploadCredsResponse_Result,
    writer: _m0.Writer = _m0.Writer.create(),
  ): _m0.Writer {
    if (message.token !== "") {
      writer.uint32(18).string(message.token);
    }
    if (message.backend !== undefined) {
      CASBackendItem.encode(message.backend, writer.uint32(26).fork()).ldelim();
    }
    return writer;
  },

  decode(input: _m0.Reader | Uint8Array, length?: number): AttestationServiceGetUploadCredsResponse_Result {
    const reader = input instanceof _m0.Reader ? input : _m0.Reader.create(input);
    let end = length === undefined ? reader.len : reader.pos + length;
    const message = createBaseAttestationServiceGetUploadCredsResponse_Result();
    while (reader.pos < end) {
      const tag = reader.uint32();
      switch (tag >>> 3) {
        case 2:
          if (tag !== 18) {
            break;
          }

          message.token = reader.string();
          continue;
        case 3:
          if (tag !== 26) {
            break;
          }

          message.backend = CASBackendItem.decode(reader, reader.uint32());
          continue;
      }
      if ((tag & 7) === 4 || tag === 0) {
        break;
      }
      reader.skipType(tag & 7);
    }
    return message;
  },

  fromJSON(object: any): AttestationServiceGetUploadCredsResponse_Result {
    return {
      token: isSet(object.token) ? String(object.token) : "",
      backend: isSet(object.backend) ? CASBackendItem.fromJSON(object.backend) : undefined,
    };
  },

  toJSON(message: AttestationServiceGetUploadCredsResponse_Result): unknown {
    const obj: any = {};
    message.token !== undefined && (obj.token = message.token);
    message.backend !== undefined &&
      (obj.backend = message.backend ? CASBackendItem.toJSON(message.backend) : undefined);
    return obj;
  },

  create<I extends Exact<DeepPartial<AttestationServiceGetUploadCredsResponse_Result>, I>>(
    base?: I,
  ): AttestationServiceGetUploadCredsResponse_Result {
    return AttestationServiceGetUploadCredsResponse_Result.fromPartial(base ?? {});
  },

  fromPartial<I extends Exact<DeepPartial<AttestationServiceGetUploadCredsResponse_Result>, I>>(
    object: I,
  ): AttestationServiceGetUploadCredsResponse_Result {
    const message = createBaseAttestationServiceGetUploadCredsResponse_Result();
    message.token = object.token ?? "";
    message.backend = (object.backend !== undefined && object.backend !== null)
      ? CASBackendItem.fromPartial(object.backend)
      : undefined;
    return message;
  },
};

/** This service is used by the CLI to generate attestation */
export interface AttestationService {
  FindOrCreateWorkflow(
    request: DeepPartial<FindOrCreateWorkflowRequest>,
    metadata?: grpc.Metadata,
  ): Promise<FindOrCreateWorkflowResponse>;
  GetContract(
    request: DeepPartial<AttestationServiceGetContractRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetContractResponse>;
  Init(
    request: DeepPartial<AttestationServiceInitRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceInitResponse>;
  Store(
    request: DeepPartial<AttestationServiceStoreRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceStoreResponse>;
  /**
   * There is another endpoint to get credentials via casCredentialsService.Get
   * This one is kept since it leverages robot-accounts in the context of a workflow
   */
  GetUploadCreds(
    request: DeepPartial<AttestationServiceGetUploadCredsRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetUploadCredsResponse>;
  Cancel(
    request: DeepPartial<AttestationServiceCancelRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceCancelResponse>;
  /** Record a progress event on a run that is in progress. Informational only. */
  RecordEvent(
    request: DeepPartial<AttestationServiceRecordEventRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceRecordEventResponse>;
  /** Get policies from remote providers */
  GetPolicy(
    request: DeepPartial<AttestationServiceGetPolicyRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetPolicyResponse>;
  GetPolicyGroup(
    request: DeepPartial<AttestationServiceGetPolicyGroupRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetPolicyGroupResponse>;
}

export class AttestationServiceClientImpl implements AttestationService {
  private readonly rpc: Rpc;

  constructor(rpc: Rpc) {
    this.rpc = rpc;
    this.FindOrCreateWorkflow = this.FindOrCreateWorkflow.bind(this);
    this.GetContract = this.GetContract.bind(this);
    this.Init = this.Init.bind(this);
    this.Store = this.Store.bind(this);
    this.GetUploadCreds = this.GetUploadCreds.bind(this);
    this.Cancel = this.Cancel.bind(this);
    this.RecordEvent = this.RecordEvent.bind(this);
    this.GetPolicy = this.GetPolicy.bind(this);
    this.GetPolicyGroup = this.GetPolicyGroup.bind(this);
  }

  FindOrCreateWorkflow(
    request: DeepPartial<FindOrCreateWorkflowRequest>,
    metadata?: grpc.Metadata,
  ): Promise<FindOrCreateWorkflowResponse> {
    return this.rpc.unary(
      AttestationServiceFindOrCreateWorkflowDesc,
      FindOrCreateWorkflowRequest.fromPartial(request),
      metadata,
    );
  }

  GetContract(
    request: DeepPartial<AttestationServiceGetContractRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetContractResponse> {
    return this.rpc.unary(
      AttestationServiceGetContractDesc,
      AttestationServiceGetContractRequest.fromPartial(request),
      metadata,
    );
  }

  Init(
    request: DeepPartial<AttestationServiceInitRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceInitResponse> {
    return this.rpc.unary(AttestationServiceInitDesc, AttestationServiceInitRequest.fromPartial(request), metadata);
  }

  Store(
    request: DeepPartial<AttestationServiceStoreRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceStoreResponse> {
    return this.rpc.unary(AttestationServiceStoreDesc, AttestationServiceStoreRequest.fromPartial(request), metadata);
  }

  GetUploadCreds(
    request: DeepPartial<AttestationServiceGetUploadCredsRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetUploadCredsResponse> {
    return this.rpc.unary(
      AttestationServiceGetUploadCredsDesc,
      AttestationServiceGetUploadCredsRequest.fromPartial(request),
      metadata,
    );
  }

  Cancel(
    request: DeepPartial<AttestationServiceCancelRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceCancelResponse> {
    return this.rpc.unary(AttestationServiceCancelDesc, AttestationServiceCancelRequest.fromPartial(request), metadata);
  }

  RecordEvent(
    request: DeepPartial<AttestationServiceRecordEventRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceRecordEventResponse> {
    return this.rpc.unary(
      AttestationServiceRecordEventDesc,
      AttestationServiceRecordEventRequest.fromPartial(request),
      metadata,
    );
  }

  GetPolicy(
    request: DeepPartial<AttestationServiceGetPolicyRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetPolicyResponse> {
    return this.rpc.unary(
      AttestationServiceGetPolicyDesc,
      AttestationServiceGetPolicyRequest.fromPartial(request),
      metadata,
    );
  }

  GetPolicyGroup(
    request: DeepPartial<AttestationServiceGetPolicyGroupRequest>,
    metadata?: grpc.Metadata,
  ): Promise<AttestationServiceGetPolicyGroupResponse> {
    return this.rpc.unary(
      AttestationServiceGetPolicyGroupDesc,
      AttestationServiceGetPolicyGroupRequest.fromPartial(request),
      metadata,
    );
  }
}

export const AttestationServiceDesc = { serviceName: "controlplane.v1.AttestationService" };

export const AttestationServiceFindOrCreateWorkflowDesc: UnaryMethodDefinitionish = {
  methodName: "FindOrCreateWorkflow",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return FindOrCreateWorkflowRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = FindOrCreateWorkflowResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceGetContractDesc: UnaryMethodDefinitionish = {
  methodName: "GetContract",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceGetContractRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceGetContractResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceInitDesc: UnaryMethodDefinitionish = {
  methodName: "Init",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceInitRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceInitResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceStoreDesc: UnaryMethodDefinitionish = {
  methodName: "Store",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceStoreRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceStoreResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceGetUploadCredsDesc: UnaryMethodDefinitionish = {
  methodName: "GetUploadCreds",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceGetUploadCredsRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceGetUploadCredsResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceCancelDesc: UnaryMethodDefinitionish = {
  methodName: "Cancel",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceCancelRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceCancelResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceRecordEventDesc: UnaryMethodDefinitionish = {
  methodName: "RecordEvent",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceRecordEventRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceRecordEventResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceGetPolicyDesc: UnaryMethodDefinitionish = {
  methodName: "GetPolicy",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceGetPolicyRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceGetPolicyResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const AttestationServiceGetPolicyGroupDesc: UnaryMethodDefinitionish = {
  methodName: "GetPolicyGroup",
  service: AttestationServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return AttestationServiceGetPolicyGroupRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = AttestationServiceGetPolicyGroupResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

/** Administrative service for the operator */
export interface WorkflowRunService {
  List(
    request: DeepPartial<WorkflowRunServiceListRequest>,
    metadata?: grpc.Metadata,
  ): Promise<WorkflowRunServiceListResponse>;
  View(
    request: DeepPartial<WorkflowRunServiceViewRequest>,
    metadata?: grpc.Metadata,
  ): Promise<WorkflowRunServiceViewResponse>;
  /** Progress and timeline of a run. Clients poll it while the run is in progress. */
  GetProgress(
    request: DeepPartial<WorkflowRunServiceGetProgressRequest>,
    metadata?: grpc.Metadata,
  ): Promise<WorkflowRunServiceGetProgressResponse>;
}

export class WorkflowRunServiceClientImpl implements WorkflowRunService {
  private readonly rpc: Rpc;

  constructor(rpc: Rpc) {
    this.rpc = rpc;
    this.List = this.List.bind(this);
    this.View = this.View.bind(this);
    this.GetProgress = this.GetProgress.bind(this);
  }

  List(
    request: DeepPartial<WorkflowRunServiceListRequest>,
    metadata?: grpc.Metadata,
  ): Promise<WorkflowRunServiceListResponse> {
    return this.rpc.unary(WorkflowRunServiceListDesc, WorkflowRunServiceListRequest.fromPartial(request), metadata);
  }

  View(
    request: DeepPartial<WorkflowRunServiceViewRequest>,
    metadata?: grpc.Metadata,
  ): Promise<WorkflowRunServiceViewResponse> {
    return this.rpc.unary(WorkflowRunServiceViewDesc, WorkflowRunServiceViewRequest.fromPartial(request), metadata);
  }

  GetProgress(
    request: DeepPartial<WorkflowRunServiceGetProgressRequest>,
    metadata?: grpc.Metadata,
  ): Promise<WorkflowRunServiceGetProgressResponse> {
    return this.rpc.unary(
      WorkflowRunServiceGetProgressDesc,
      WorkflowRunServiceGetProgressRequest.fromPartial(request),
      metadata,
    );
  }
}

export const WorkflowRunServiceDesc = { serviceName: "controlplane.v1.WorkflowRunService" };

export const WorkflowRunServiceListDesc: UnaryMethodDefinitionish = {
  methodName: "List",
  service: WorkflowRunServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return WorkflowRunServiceListRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = WorkflowRunServiceListResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const WorkflowRunServiceViewDesc: UnaryMethodDefinitionish = {
  methodName: "View",
  service: WorkflowRunServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return WorkflowRunServiceViewRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = WorkflowRunServiceViewResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

export const WorkflowRunServiceGetProgressDesc: UnaryMethodDefinitionish = {
  methodName: "GetProgress",
  service: WorkflowRunServiceDesc,
  requestStream: false,
  responseStream: false,
  requestType: {
    serializeBinary() {
      return WorkflowRunServiceGetProgressRequest.encode(this).finish();
    },
  } as any,
  responseType: {
    deserializeBinary(data: Uint8Array) {
      const value = WorkflowRunServiceGetProgressResponse.decode(data);
      return {
        ...value,
        toObject() {
          return value;
        },
      };
    },
  } as any,
};

interface UnaryMethodDefinitionishR extends grpc.UnaryMethodDefinition<any, any> {
  requestStream: any;
  responseStream: any;
}

type UnaryMethodDefinitionish = UnaryMethodDefinitionishR;

interface Rpc {
  unary<T extends UnaryMethodDefinitionish>(
    methodDesc: T,
    request: any,
    metadata: grpc.Metadata | undefined,
  ): Promise<any>;
}

export class GrpcWebImpl {
  private host: string;
  private options: {
    transport?: grpc.TransportFactory;

    debug?: boolean;
    metadata?: grpc.Metadata;
    upStreamRetryCodes?: number[];
  };

  constructor(
    host: string,
    options: {
      transport?: grpc.TransportFactory;

      debug?: boolean;
      metadata?: grpc.Metadata;
      upStreamRetryCodes?: number[];
    },
  ) {
    this.host = host;
    this.options = options;
  }

  unary<T extends UnaryMethodDefinitionish>(
    methodDesc: T,
    _request: any,
    metadata: grpc.Metadata | undefined,
  ): Promise<any> {
    const request = { ..._request, ...methodDesc.requestType };
    const maybeCombinedMetadata = metadata && this.options.metadata
      ? new BrowserHeaders({ ...this.options?.metadata.headersMap, ...metadata?.headersMap })
      : metadata || this.options.metadata;
    return new Promise((resolve, reject) => {
      grpc.unary(methodDesc, {
        request,
        host: this.host,
        metadata: maybeCombinedMetadata,
        transport: this.options.transport,
        debug: this.options.debug,
        onEnd: function (response) {
          if (response.status === grpc.Code.OK) {
            resolve(response.message!.toObject());
          } else {
            const err = new GrpcWebError(response.statusMessage, response.status, response.trailers);
            reject(err);
          }
        },
      });
    });
  }
}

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

function longToNumber(long: Long): number {
  if (long.gt(Number.MAX_SAFE_INTEGER)) {
    throw new tsProtoGlobalThis.Error("Value is larger than Number.MAX_SAFE_INTEGER");
  }
  return long.toNumber();
}

if (_m0.util.Long !== Long) {
  _m0.util.Long = Long as any;
  _m0.configure();
}

function isSet(value: any): boolean {
  return value !== null && value !== undefined;
}

export class GrpcWebError extends tsProtoGlobalThis.Error {
  constructor(message: string, public code: grpc.Code, public metadata: grpc.Metadata) {
    super(message);
  }
}
