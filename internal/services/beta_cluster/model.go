// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package beta_cluster

import (
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/apijson"
	"github.com/togethercomputer/terraform-provider-together/internal/customfield"
)

type BetaClusterModel struct {
	ID                       types.String                                                        `tfsdk:"id" json:"-,computed"`
	ClusterID                types.String                                                        `tfsdk:"cluster_id" json:"cluster_id,computed"`
	ClusterName              types.String                                                        `tfsdk:"cluster_name" json:"cluster_name,required"`
	GPUType                  types.String                                                        `tfsdk:"gpu_type" json:"gpu_type,required"`
	Region                   types.String                                                        `tfsdk:"region" json:"region,required"`
	AutoScale                types.Bool                                                          `tfsdk:"auto_scale" json:"auto_scale,optional,no_refresh"`
	AutoScaleMaxGPUs         types.Int64                                                         `tfsdk:"auto_scale_max_gpus" json:"auto_scale_max_gpus,optional,no_refresh"`
	CapacityPoolID           types.String                                                        `tfsdk:"capacity_pool_id" json:"capacity_pool_id,optional"`
	CudaVersion              types.String                                                        `tfsdk:"cuda_version" json:"cuda_version,optional"`
	NvidiaDriverVersion      types.String                                                        `tfsdk:"nvidia_driver_version" json:"nvidia_driver_version,optional"`
	NvidiaVersionID          types.String                                                        `tfsdk:"nvidia_version_id" json:"nvidia_version_id,optional,no_refresh"`
	ProjectID                types.String                                                        `tfsdk:"project_id" json:"project_id,optional"`
	ReservationStartTime     timetypes.RFC3339                                                   `tfsdk:"reservation_start_time" json:"reservation_start_time,optional" format:"date-time"`
	SlurmImage               types.String                                                        `tfsdk:"slurm_image" json:"slurm_image,optional,no_refresh"`
	SlurmShmSizeGib          types.Int64                                                         `tfsdk:"slurm_shm_size_gib" json:"slurm_shm_size_gib,optional"`
	VolumeID                 types.String                                                        `tfsdk:"volume_id" json:"volume_id,optional,no_refresh"`
	AcceptanceTestsParams    *BetaClusterAcceptanceTestsParamsModel                              `tfsdk:"acceptance_tests_params" json:"acceptance_tests_params,optional,no_refresh"`
	OidcConfig               *BetaClusterOidcConfigModel                                         `tfsdk:"oidc_config" json:"oidc_config,optional"`
	AutoScaled               types.Bool                                                          `tfsdk:"auto_scaled" json:"auto_scaled,computed_optional,no_refresh"`
	InstallTraefik           types.Bool                                                          `tfsdk:"install_traefik" json:"install_traefik,computed_optional"`
	NumGPUs                  types.Int64                                                         `tfsdk:"num_gpus" json:"num_gpus,required"`
	ClusterType              types.String                                                        `tfsdk:"cluster_type" json:"cluster_type,optional"`
	NumCapacityPoolGPUs      types.Int64                                                         `tfsdk:"num_capacity_pool_gpus" json:"num_capacity_pool_gpus,optional"`
	NumPreemptibleGPUs       types.Int64                                                         `tfsdk:"num_preemptible_gpus" json:"num_preemptible_gpus,optional,no_refresh"`
	NumReservedGPUs          types.Int64                                                         `tfsdk:"num_reserved_gpus" json:"num_reserved_gpus,optional"`
	ReservationEndTime       timetypes.RFC3339                                                   `tfsdk:"reservation_end_time" json:"reservation_end_time,optional" format:"date-time"`
	AddOns                   *[]*BetaClusterAddOnsModel                                          `tfsdk:"add_ons" json:"add_ons,optional"`
	ClusterConfig            *BetaClusterClusterConfigModel                                      `tfsdk:"cluster_config" json:"cluster_config,optional"`
	AllocatedPreemptibleGPUs types.Int64                                                         `tfsdk:"allocated_preemptible_gpus" json:"allocated_preemptible_gpus,computed"`
	BillingType              types.String                                                        `tfsdk:"billing_type" json:"billing_type,computed"`
	ControlPlaneReady        types.Bool                                                          `tfsdk:"control_plane_ready" json:"control_plane_ready,computed"`
	CreatedAt                timetypes.RFC3339                                                   `tfsdk:"created_at" json:"created_at,computed" format:"date-time"`
	DesiredPreemptibleGPUs   types.Int64                                                         `tfsdk:"desired_preemptible_gpus" json:"desired_preemptible_gpus,computed"`
	DurationHours            types.Int64                                                         `tfsdk:"duration_hours" json:"duration_hours,computed"`
	FirstReadyAt             timetypes.RFC3339                                                   `tfsdk:"first_ready_at" json:"first_ready_at,computed" format:"date-time"`
	IsInSubstrate            types.Bool                                                          `tfsdk:"is_in_substrate" json:"is_in_substrate,computed"`
	KubeConfig               types.String                                                        `tfsdk:"kube_config" json:"kube_config,computed"`
	MachineClusterID         types.String                                                        `tfsdk:"machine_cluster_id" json:"machine_cluster_id,computed"`
	NumCPUWorkers            types.Int64                                                         `tfsdk:"num_cpu_workers" json:"num_cpu_workers,computed"`
	NvidiaDriverVersionID    types.String                                                        `tfsdk:"nvidia_driver_version_id" json:"nvidia_driver_version_id,computed"`
	OsImage                  types.String                                                        `tfsdk:"os_image" json:"os_image,computed"`
	Status                   types.String                                                        `tfsdk:"status" json:"status,computed"`
	UmsOrgID                 types.String                                                        `tfsdk:"ums_org_id" json:"ums_org_id,computed"`
	UmsProjectID             types.String                                                        `tfsdk:"ums_project_id" json:"ums_project_id,computed"`
	ControlPlaneNodes        customfield.NestedObjectList[BetaClusterControlPlaneNodesModel]     `tfsdk:"control_plane_nodes" json:"control_plane_nodes,computed"`
	DeletedGPUWorkerNodes    customfield.NestedObjectList[BetaClusterDeletedGPUWorkerNodesModel] `tfsdk:"deleted_gpu_worker_nodes" json:"deleted_gpu_worker_nodes,computed"`
	GPUWorkerNodes           customfield.NestedObjectList[BetaClusterGPUWorkerNodesModel]        `tfsdk:"gpu_worker_nodes" json:"gpu_worker_nodes,computed"`
	NodeLifecycleEvents      customfield.NestedObjectList[BetaClusterNodeLifecycleEventsModel]   `tfsdk:"node_lifecycle_events" json:"node_lifecycle_events,computed"`
	PhaseTransitions         customfield.NestedObjectList[BetaClusterPhaseTransitionsModel]      `tfsdk:"phase_transitions" json:"phase_transitions,computed"`
	Volumes                  customfield.NestedObjectList[BetaClusterVolumesModel]               `tfsdk:"volumes" json:"volumes,computed"`
}

func (m BetaClusterModel) MarshalJSON() (data []byte, err error) {
	return apijson.MarshalRoot(m)
}

// <CustomCode>
// For Terraform to be stateful with Instant Clusters, we force the billing type to be ON_DEMAND.
type InternalBetaClusterModel struct {
	BetaClusterModel
	BillingType       types.String                                                    `tfsdk:"billing_type" json:"billing_type,required,no_refresh"`
}

func (m InternalBetaClusterModel) MarshalJSON() (data []byte, err error) {
	return apijson.MarshalRoot(m)
}
// </CustomCode>

func (m BetaClusterModel) MarshalJSONForUpdate(state BetaClusterModel) (data []byte, err error) {
	return apijson.MarshalForUpdate(m, state)
}

type BetaClusterAcceptanceTestsParamsModel struct {
	DcgmDiagLevel         types.String `tfsdk:"dcgm_diag_level" json:"dcgm_diag_level,optional"`
	DcgmDiagSkipped       types.Bool   `tfsdk:"dcgm_diag_skipped" json:"dcgm_diag_skipped,optional"`
	Enabled               types.Bool   `tfsdk:"enabled" json:"enabled,optional"`
	GPUBurnDuration       types.Int64  `tfsdk:"gpu_burn_duration" json:"gpu_burn_duration,optional"`
	GPUBurnSkipped        types.Bool   `tfsdk:"gpu_burn_skipped" json:"gpu_burn_skipped,optional"`
	NcclMultiNodeSkipped  types.Bool   `tfsdk:"nccl_multi_node_skipped" json:"nccl_multi_node_skipped,optional"`
	NcclSingleNodeSkipped types.Bool   `tfsdk:"nccl_single_node_skipped" json:"nccl_single_node_skipped,optional"`
	StorageSkipped        types.Bool   `tfsdk:"storage_skipped" json:"storage_skipped,optional"`
}

type BetaClusterOidcConfigModel struct {
	ClientID       types.String `tfsdk:"client_id" json:"client_id,required"`
	GroupClaim     types.String `tfsdk:"group_claim" json:"group_claim,required"`
	GroupPrefix    types.String `tfsdk:"group_prefix" json:"group_prefix,required"`
	IssuerURL      types.String `tfsdk:"issuer_url" json:"issuer_url,required"`
	UsernameClaim  types.String `tfsdk:"username_claim" json:"username_claim,required"`
	UsernamePrefix types.String `tfsdk:"username_prefix" json:"username_prefix,required"`
	CaCert         types.String `tfsdk:"ca_cert" json:"ca_cert,optional"`
}

type BetaClusterAddOnsModel struct {
	AddOnType types.String                  `tfsdk:"add_on_type" json:"add_on_type,required"`
	Name      types.String                  `tfsdk:"name" json:"name,required"`
	Config    *BetaClusterAddOnsConfigModel `tfsdk:"config" json:"config,optional"`
}

type BetaClusterAddOnsConfigModel struct {
	Dashboard *BetaClusterAddOnsConfigDashboardModel `tfsdk:"dashboard" json:"dashboard,optional"`
	Headlamp  *BetaClusterAddOnsConfigHeadlampModel  `tfsdk:"headlamp" json:"headlamp,optional"`
	Ingress   *BetaClusterAddOnsConfigIngressModel   `tfsdk:"ingress" json:"ingress,optional"`
	SlurmWeb  *BetaClusterAddOnsConfigSlurmWebModel  `tfsdk:"slurm_web" json:"slurm_web,optional"`
	Torchpass *BetaClusterAddOnsConfigTorchpassModel `tfsdk:"torchpass" json:"torchpass,optional"`
}

type BetaClusterAddOnsConfigDashboardModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterAddOnsConfigHeadlampModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterAddOnsConfigIngressModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterAddOnsConfigSlurmWebModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterAddOnsConfigTorchpassModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterClusterConfigModel struct {
	LoadBalancer               types.String                                      `tfsdk:"load_balancer" json:"load_balancer,required"`
	GPUOperatorVersion         types.String                                      `tfsdk:"gpu_operator_version" json:"gpu_operator_version,optional"`
	Ingress                    *BetaClusterClusterConfigIngressModel             `tfsdk:"ingress" json:"ingress,optional"`
	JumphostEnabled            types.Bool                                        `tfsdk:"jumphost_enabled" json:"jumphost_enabled,optional"`
	KubernetesDashboardEnabled types.Bool                                        `tfsdk:"kubernetes_dashboard_enabled" json:"kubernetes_dashboard_enabled,optional"`
	NetworkOperatorVersion     types.String                                      `tfsdk:"network_operator_version" json:"network_operator_version,optional"`
	Observability              *BetaClusterClusterConfigObservabilityModel       `tfsdk:"observability" json:"observability,optional"`
	SlurmStartupScripts        *BetaClusterClusterConfigSlurmStartupScriptsModel `tfsdk:"slurm_startup_scripts" json:"slurm_startup_scripts,optional"`
	SSHCaEnabled               types.Bool                                        `tfsdk:"ssh_ca_enabled" json:"ssh_ca_enabled,optional"`
}

type BetaClusterClusterConfigIngressModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterClusterConfigObservabilityModel struct {
	Enabled types.Bool `tfsdk:"enabled" json:"enabled,optional"`
}

type BetaClusterClusterConfigSlurmStartupScriptsModel struct {
	ControllerEpilog  types.String `tfsdk:"controller_epilog" json:"controller_epilog,optional"`
	ControllerProlog  types.String `tfsdk:"controller_prolog" json:"controller_prolog,optional"`
	ExtraSlurmConf    types.String `tfsdk:"extra_slurm_conf" json:"extra_slurm_conf,optional"`
	LoginInitScript   types.String `tfsdk:"login_init_script" json:"login_init_script,optional"`
	NodesetInitScript types.String `tfsdk:"nodeset_init_script" json:"nodeset_init_script,optional"`
	WorkerEpilog      types.String `tfsdk:"worker_epilog" json:"worker_epilog,optional"`
	WorkerProlog      types.String `tfsdk:"worker_prolog" json:"worker_prolog,optional"`
}

type BetaClusterControlPlaneNodesModel struct {
	HostName         types.String                                                                    `tfsdk:"host_name" json:"host_name,computed"`
	MemoryGib        types.Float64                                                                   `tfsdk:"memory_gib" json:"memory_gib,computed"`
	Network          types.String                                                                    `tfsdk:"network" json:"network,computed"`
	NodeID           types.String                                                                    `tfsdk:"node_id" json:"node_id,computed"`
	NumCPUCores      types.Int64                                                                     `tfsdk:"num_cpu_cores" json:"num_cpu_cores,computed"`
	PhaseTransitions customfield.NestedObjectList[BetaClusterControlPlaneNodesPhaseTransitionsModel] `tfsdk:"phase_transitions" json:"phase_transitions,computed"`
	Status           types.String                                                                    `tfsdk:"status" json:"status,computed"`
	PublicIpv4       types.String                                                                    `tfsdk:"public_ipv4" json:"public_ipv4,computed"`
}

type BetaClusterControlPlaneNodesPhaseTransitionsModel struct {
	Phase          types.String      `tfsdk:"phase" json:"phase,computed"`
	TransitionTime timetypes.RFC3339 `tfsdk:"transition_time" json:"transition_time,computed" format:"date-time"`
}

type BetaClusterDeletedGPUWorkerNodesModel struct {
	HostName               types.String                                                                        `tfsdk:"host_name" json:"host_name,computed"`
	MemoryGib              types.Float64                                                                       `tfsdk:"memory_gib" json:"memory_gib,computed"`
	Networks               customfield.List[types.String]                                                      `tfsdk:"networks" json:"networks,computed"`
	NodeID                 types.String                                                                        `tfsdk:"node_id" json:"node_id,computed"`
	NumCPUCores            types.Int64                                                                         `tfsdk:"num_cpu_cores" json:"num_cpu_cores,computed"`
	NumGPUs                types.Int64                                                                         `tfsdk:"num_gpus" json:"num_gpus,computed"`
	PhaseTransitions       customfield.NestedObjectList[BetaClusterDeletedGPUWorkerNodesPhaseTransitionsModel] `tfsdk:"phase_transitions" json:"phase_transitions,computed"`
	Status                 types.String                                                                        `tfsdk:"status" json:"status,computed"`
	AutoRemediationEnabled types.Bool                                                                          `tfsdk:"auto_remediation_enabled" json:"auto_remediation_enabled,computed"`
	DeletedAt              timetypes.RFC3339                                                                   `tfsdk:"deleted_at" json:"deleted_at,computed" format:"date-time"`
	EphemeralStorage       types.String                                                                        `tfsdk:"ephemeral_storage" json:"ephemeral_storage,computed"`
	IbHcaCount             types.Int64                                                                         `tfsdk:"ib_hca_count" json:"ib_hca_count,computed"`
	IbHcaType              types.String                                                                        `tfsdk:"ib_hca_type" json:"ib_hca_type,computed"`
	InstanceID             types.String                                                                        `tfsdk:"instance_id" json:"instance_id,computed"`
	LatestRemediation      customfield.NestedObject[BetaClusterDeletedGPUWorkerNodesLatestRemediationModel]    `tfsdk:"latest_remediation" json:"latest_remediation,computed"`
	MarkedForDeletion      types.Bool                                                                          `tfsdk:"marked_for_deletion" json:"marked_for_deletion,computed"`
	NvswitchCount          types.Int64                                                                         `tfsdk:"nvswitch_count" json:"nvswitch_count,computed"`
	NvswitchType           types.String                                                                        `tfsdk:"nvswitch_type" json:"nvswitch_type,computed"`
	PublicIpv4             types.String                                                                        `tfsdk:"public_ipv4" json:"public_ipv4,computed"`
	SlurmWorkerHostname    types.String                                                                        `tfsdk:"slurm_worker_hostname" json:"slurm_worker_hostname,computed"`
}

type BetaClusterDeletedGPUWorkerNodesPhaseTransitionsModel struct {
	Phase          types.String      `tfsdk:"phase" json:"phase,computed"`
	TransitionTime timetypes.RFC3339 `tfsdk:"transition_time" json:"transition_time,computed" format:"date-time"`
}

type BetaClusterDeletedGPUWorkerNodesLatestRemediationModel struct {
	ID                        types.String                                                                                     `tfsdk:"id" json:"id,computed"`
	ClusterID                 types.String                                                                                     `tfsdk:"cluster_id" json:"cluster_id,computed"`
	InstanceID                types.String                                                                                     `tfsdk:"instance_id" json:"instance_id,computed"`
	Mode                      types.String                                                                                     `tfsdk:"mode" json:"mode,computed"`
	State                     types.String                                                                                     `tfsdk:"state" json:"state,computed"`
	Trigger                   types.String                                                                                     `tfsdk:"trigger" json:"trigger,computed"`
	ActiveHealthCheckRunID    types.String                                                                                     `tfsdk:"active_health_check_run_id" json:"active_health_check_run_id,computed"`
	CreateTime                timetypes.RFC3339                                                                                `tfsdk:"create_time" json:"create_time,computed" format:"date-time"`
	EndTime                   timetypes.RFC3339                                                                                `tfsdk:"end_time" json:"end_time,computed" format:"date-time"`
	ErrorMessage              types.String                                                                                     `tfsdk:"error_message" json:"error_message,computed"`
	InstanceName              types.String                                                                                     `tfsdk:"instance_name" json:"instance_name,computed"`
	LinkedAlerts              customfield.NestedObjectList[BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsModel] `tfsdk:"linked_alerts" json:"linked_alerts,computed"`
	PassiveHealthCheckEventID types.String                                                                                     `tfsdk:"passive_health_check_event_id" json:"passive_health_check_event_id,computed"`
	Reason                    types.String                                                                                     `tfsdk:"reason" json:"reason,computed"`
	RequestedBy               types.String                                                                                     `tfsdk:"requested_by" json:"requested_by,computed"`
	ReviewComment             types.String                                                                                     `tfsdk:"review_comment" json:"review_comment,computed"`
	ReviewTime                timetypes.RFC3339                                                                                `tfsdk:"review_time" json:"review_time,computed" format:"date-time"`
	ReviewedBy                types.String                                                                                     `tfsdk:"reviewed_by" json:"reviewed_by,computed"`
	StartTime                 timetypes.RFC3339                                                                                `tfsdk:"start_time" json:"start_time,computed" format:"date-time"`
	UpdateTime                timetypes.RFC3339                                                                                `tfsdk:"update_time" json:"update_time,computed" format:"date-time"`
}

type BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsModel struct {
	AlertName                 types.String                                                                                           `tfsdk:"alert_name" json:"alert_name,computed"`
	Annotation                customfield.NestedObject[BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationModel] `tfsdk:"annotation" json:"annotation,computed"`
	Annotations               customfield.Map[types.String]                                                                          `tfsdk:"annotations" json:"annotations,computed"`
	ClusterID                 types.String                                                                                           `tfsdk:"cluster_id" json:"cluster_id,computed"`
	PassiveHealthCheckAlertID types.String                                                                                           `tfsdk:"passive_health_check_alert_id" json:"passive_health_check_alert_id,computed"`
	Severity                  types.String                                                                                           `tfsdk:"severity" json:"severity,computed"`
	StartedAt                 timetypes.RFC3339                                                                                      `tfsdk:"started_at" json:"started_at,computed" format:"date-time"`
	TargetVm                  types.String                                                                                           `tfsdk:"target_vm" json:"target_vm,computed"`
	InstanceID                types.String                                                                                           `tfsdk:"instance_id" json:"instance_id,computed"`
	NodeRemediationIntentID   types.String                                                                                           `tfsdk:"node_remediation_intent_id" json:"node_remediation_intent_id,computed"`
	ResolvedAt                timetypes.RFC3339                                                                                      `tfsdk:"resolved_at" json:"resolved_at,computed" format:"date-time"`
}

type BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationModel struct {
	Description          types.String                                                                                                               `tfsdk:"description" json:"description,computed"`
	SummaryLine          types.String                                                                                                               `tfsdk:"summary_line" json:"summary_line,computed"`
	Title                types.String                                                                                                               `tfsdk:"title" json:"title,computed"`
	SlurmNodeUnavailable customfield.NestedObject[BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationSlurmNodeUnavailableModel] `tfsdk:"slurm_node_unavailable" json:"slurm_node_unavailable,computed"`
	Xid                  customfield.NestedObject[BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidModel]                  `tfsdk:"xid" json:"xid,computed"`
}

type BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationSlurmNodeUnavailableModel struct {
	Reason types.String `tfsdk:"reason" json:"reason,computed"`
}

type BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidModel struct {
	Events customfield.NestedObjectList[BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidEventsModel] `tfsdk:"events" json:"events,computed"`
}

type BetaClusterDeletedGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidEventsModel struct {
	BetaClusterRemediationCount types.Int64  `tfsdk:"beta_cluster_remediation_count" json:"count,computed"`
	Mnemonic                    types.String `tfsdk:"mnemonic" json:"mnemonic,computed"`
	XidCode                     types.String `tfsdk:"xid_code" json:"xid_code,computed"`
}

type BetaClusterGPUWorkerNodesModel struct {
	HostName               types.String                                                                 `tfsdk:"host_name" json:"host_name,computed"`
	MemoryGib              types.Float64                                                                `tfsdk:"memory_gib" json:"memory_gib,computed"`
	Networks               customfield.List[types.String]                                               `tfsdk:"networks" json:"networks,computed"`
	NodeID                 types.String                                                                 `tfsdk:"node_id" json:"node_id,computed"`
	NumCPUCores            types.Int64                                                                  `tfsdk:"num_cpu_cores" json:"num_cpu_cores,computed"`
	NumGPUs                types.Int64                                                                  `tfsdk:"num_gpus" json:"num_gpus,computed"`
	PhaseTransitions       customfield.NestedObjectList[BetaClusterGPUWorkerNodesPhaseTransitionsModel] `tfsdk:"phase_transitions" json:"phase_transitions,computed"`
	Status                 types.String                                                                 `tfsdk:"status" json:"status,computed"`
	AutoRemediationEnabled types.Bool                                                                   `tfsdk:"auto_remediation_enabled" json:"auto_remediation_enabled,computed"`
	DeletedAt              timetypes.RFC3339                                                            `tfsdk:"deleted_at" json:"deleted_at,computed" format:"date-time"`
	EphemeralStorage       types.String                                                                 `tfsdk:"ephemeral_storage" json:"ephemeral_storage,computed"`
	IbHcaCount             types.Int64                                                                  `tfsdk:"ib_hca_count" json:"ib_hca_count,computed"`
	IbHcaType              types.String                                                                 `tfsdk:"ib_hca_type" json:"ib_hca_type,computed"`
	InstanceID             types.String                                                                 `tfsdk:"instance_id" json:"instance_id,computed"`
	LatestRemediation      customfield.NestedObject[BetaClusterGPUWorkerNodesLatestRemediationModel]    `tfsdk:"latest_remediation" json:"latest_remediation,computed"`
	MarkedForDeletion      types.Bool                                                                   `tfsdk:"marked_for_deletion" json:"marked_for_deletion,computed"`
	NvswitchCount          types.Int64                                                                  `tfsdk:"nvswitch_count" json:"nvswitch_count,computed"`
	NvswitchType           types.String                                                                 `tfsdk:"nvswitch_type" json:"nvswitch_type,computed"`
	PublicIpv4             types.String                                                                 `tfsdk:"public_ipv4" json:"public_ipv4,computed"`
	SlurmWorkerHostname    types.String                                                                 `tfsdk:"slurm_worker_hostname" json:"slurm_worker_hostname,computed"`
}

type BetaClusterGPUWorkerNodesPhaseTransitionsModel struct {
	Phase          types.String      `tfsdk:"phase" json:"phase,computed"`
	TransitionTime timetypes.RFC3339 `tfsdk:"transition_time" json:"transition_time,computed" format:"date-time"`
}

type BetaClusterGPUWorkerNodesLatestRemediationModel struct {
	ID                        types.String                                                                              `tfsdk:"id" json:"id,computed"`
	ClusterID                 types.String                                                                              `tfsdk:"cluster_id" json:"cluster_id,computed"`
	InstanceID                types.String                                                                              `tfsdk:"instance_id" json:"instance_id,computed"`
	Mode                      types.String                                                                              `tfsdk:"mode" json:"mode,computed"`
	State                     types.String                                                                              `tfsdk:"state" json:"state,computed"`
	Trigger                   types.String                                                                              `tfsdk:"trigger" json:"trigger,computed"`
	ActiveHealthCheckRunID    types.String                                                                              `tfsdk:"active_health_check_run_id" json:"active_health_check_run_id,computed"`
	CreateTime                timetypes.RFC3339                                                                         `tfsdk:"create_time" json:"create_time,computed" format:"date-time"`
	EndTime                   timetypes.RFC3339                                                                         `tfsdk:"end_time" json:"end_time,computed" format:"date-time"`
	ErrorMessage              types.String                                                                              `tfsdk:"error_message" json:"error_message,computed"`
	InstanceName              types.String                                                                              `tfsdk:"instance_name" json:"instance_name,computed"`
	LinkedAlerts              customfield.NestedObjectList[BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsModel] `tfsdk:"linked_alerts" json:"linked_alerts,computed"`
	PassiveHealthCheckEventID types.String                                                                              `tfsdk:"passive_health_check_event_id" json:"passive_health_check_event_id,computed"`
	Reason                    types.String                                                                              `tfsdk:"reason" json:"reason,computed"`
	RequestedBy               types.String                                                                              `tfsdk:"requested_by" json:"requested_by,computed"`
	ReviewComment             types.String                                                                              `tfsdk:"review_comment" json:"review_comment,computed"`
	ReviewTime                timetypes.RFC3339                                                                         `tfsdk:"review_time" json:"review_time,computed" format:"date-time"`
	ReviewedBy                types.String                                                                              `tfsdk:"reviewed_by" json:"reviewed_by,computed"`
	StartTime                 timetypes.RFC3339                                                                         `tfsdk:"start_time" json:"start_time,computed" format:"date-time"`
	UpdateTime                timetypes.RFC3339                                                                         `tfsdk:"update_time" json:"update_time,computed" format:"date-time"`
}

type BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsModel struct {
	AlertName                 types.String                                                                                    `tfsdk:"alert_name" json:"alert_name,computed"`
	Annotation                customfield.NestedObject[BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationModel] `tfsdk:"annotation" json:"annotation,computed"`
	Annotations               customfield.Map[types.String]                                                                   `tfsdk:"annotations" json:"annotations,computed"`
	ClusterID                 types.String                                                                                    `tfsdk:"cluster_id" json:"cluster_id,computed"`
	PassiveHealthCheckAlertID types.String                                                                                    `tfsdk:"passive_health_check_alert_id" json:"passive_health_check_alert_id,computed"`
	Severity                  types.String                                                                                    `tfsdk:"severity" json:"severity,computed"`
	StartedAt                 timetypes.RFC3339                                                                               `tfsdk:"started_at" json:"started_at,computed" format:"date-time"`
	TargetVm                  types.String                                                                                    `tfsdk:"target_vm" json:"target_vm,computed"`
	InstanceID                types.String                                                                                    `tfsdk:"instance_id" json:"instance_id,computed"`
	NodeRemediationIntentID   types.String                                                                                    `tfsdk:"node_remediation_intent_id" json:"node_remediation_intent_id,computed"`
	ResolvedAt                timetypes.RFC3339                                                                               `tfsdk:"resolved_at" json:"resolved_at,computed" format:"date-time"`
}

type BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationModel struct {
	Description          types.String                                                                                                        `tfsdk:"description" json:"description,computed"`
	SummaryLine          types.String                                                                                                        `tfsdk:"summary_line" json:"summary_line,computed"`
	Title                types.String                                                                                                        `tfsdk:"title" json:"title,computed"`
	SlurmNodeUnavailable customfield.NestedObject[BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationSlurmNodeUnavailableModel] `tfsdk:"slurm_node_unavailable" json:"slurm_node_unavailable,computed"`
	Xid                  customfield.NestedObject[BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidModel]                  `tfsdk:"xid" json:"xid,computed"`
}

type BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationSlurmNodeUnavailableModel struct {
	Reason types.String `tfsdk:"reason" json:"reason,computed"`
}

type BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidModel struct {
	Events customfield.NestedObjectList[BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidEventsModel] `tfsdk:"events" json:"events,computed"`
}

type BetaClusterGPUWorkerNodesLatestRemediationLinkedAlertsAnnotationXidEventsModel struct {
	BetaClusterRemediationCount types.Int64  `tfsdk:"beta_cluster_remediation_count" json:"count,computed"`
	Mnemonic                    types.String `tfsdk:"mnemonic" json:"mnemonic,computed"`
	XidCode                     types.String `tfsdk:"xid_code" json:"xid_code,computed"`
}

type BetaClusterNodeLifecycleEventsModel struct {
	Message   types.String      `tfsdk:"message" json:"message,computed"`
	NodeID    types.String      `tfsdk:"node_id" json:"node_id,computed"`
	Reason    types.String      `tfsdk:"reason" json:"reason,computed"`
	Timestamp timetypes.RFC3339 `tfsdk:"timestamp" json:"timestamp,computed" format:"date-time"`
}

type BetaClusterPhaseTransitionsModel struct {
	Phase          types.String      `tfsdk:"phase" json:"phase,computed"`
	TransitionTime timetypes.RFC3339 `tfsdk:"transition_time" json:"transition_time,computed" format:"date-time"`
}

type BetaClusterVolumesModel struct {
	SizeTib    types.Int64  `tfsdk:"size_tib" json:"size_tib,computed"`
	Status     types.String `tfsdk:"status" json:"status,computed"`
	VolumeID   types.String `tfsdk:"volume_id" json:"volume_id,computed"`
	VolumeName types.String `tfsdk:"volume_name" json:"volume_name,computed"`
}
