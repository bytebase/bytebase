# Protocol Documentation
<a name="top"></a>

## Table of Contents

- [v1/annotation.proto](#v1_annotation-proto)
    - [AuditBehavior](#bytebase-v1-AuditBehavior)
    - [AuthMethod](#bytebase-v1-AuthMethod)
    - [CredentialType](#bytebase-v1-CredentialType)
    - [MCPDenialReason](#bytebase-v1-MCPDenialReason)
    - [MCPMethodClass](#bytebase-v1-MCPMethodClass)
  
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
  
- [v1/access_grant_service.proto](#v1_access_grant_service-proto)
    - [AccessGrant](#bytebase-v1-AccessGrant)
    - [ActivateAccessGrantRequest](#bytebase-v1-ActivateAccessGrantRequest)
    - [CreateAccessGrantRequest](#bytebase-v1-CreateAccessGrantRequest)
    - [GetAccessGrantRequest](#bytebase-v1-GetAccessGrantRequest)
    - [ListAccessGrantsRequest](#bytebase-v1-ListAccessGrantsRequest)
    - [ListAccessGrantsResponse](#bytebase-v1-ListAccessGrantsResponse)
    - [RevokeAccessGrantRequest](#bytebase-v1-RevokeAccessGrantRequest)
    - [SearchMyAccessGrantsRequest](#bytebase-v1-SearchMyAccessGrantsRequest)
    - [SearchMyAccessGrantsResponse](#bytebase-v1-SearchMyAccessGrantsResponse)
  
    - [AccessGrant.Status](#bytebase-v1-AccessGrant-Status)
  
    - [AccessGrantService](#bytebase-v1-AccessGrantService)
  
- [v1/common.proto](#v1_common-proto)
    - [PermissionDeniedDetail](#bytebase-v1-PermissionDeniedDetail)
    - [Position](#bytebase-v1-Position)
    - [Range](#bytebase-v1-Range)
  
    - [ApprovalStatus](#bytebase-v1-ApprovalStatus)
    - [Engine](#bytebase-v1-Engine)
    - [ExportDestination](#bytebase-v1-ExportDestination)
    - [ExportFormat](#bytebase-v1-ExportFormat)
    - [IssueStatus](#bytebase-v1-IssueStatus)
    - [RiskLevel](#bytebase-v1-RiskLevel)
    - [State](#bytebase-v1-State)
    - [StatementType](#bytebase-v1-StatementType)
    - [VCSType](#bytebase-v1-VCSType)
    - [WebhookType](#bytebase-v1-WebhookType)
  
- [v1/rollout_service.proto](#v1_rollout_service-proto)
    - [BatchCancelTaskRunsRequest](#bytebase-v1-BatchCancelTaskRunsRequest)
    - [BatchCancelTaskRunsResponse](#bytebase-v1-BatchCancelTaskRunsResponse)
    - [BatchRunTasksRequest](#bytebase-v1-BatchRunTasksRequest)
    - [BatchRunTasksResponse](#bytebase-v1-BatchRunTasksResponse)
    - [BatchSkipTasksRequest](#bytebase-v1-BatchSkipTasksRequest)
    - [BatchSkipTasksResponse](#bytebase-v1-BatchSkipTasksResponse)
    - [CreateRolloutRequest](#bytebase-v1-CreateRolloutRequest)
    - [GetRolloutRequest](#bytebase-v1-GetRolloutRequest)
    - [GetTaskRunLogRequest](#bytebase-v1-GetTaskRunLogRequest)
    - [GetTaskRunRequest](#bytebase-v1-GetTaskRunRequest)
    - [GetTaskRunSessionRequest](#bytebase-v1-GetTaskRunSessionRequest)
    - [ListRolloutsRequest](#bytebase-v1-ListRolloutsRequest)
    - [ListRolloutsResponse](#bytebase-v1-ListRolloutsResponse)
    - [ListTaskRunsRequest](#bytebase-v1-ListTaskRunsRequest)
    - [ListTaskRunsResponse](#bytebase-v1-ListTaskRunsResponse)
    - [PreviewTaskRunRollbackRequest](#bytebase-v1-PreviewTaskRunRollbackRequest)
    - [PreviewTaskRunRollbackResponse](#bytebase-v1-PreviewTaskRunRollbackResponse)
    - [Rollout](#bytebase-v1-Rollout)
    - [Stage](#bytebase-v1-Stage)
    - [Task](#bytebase-v1-Task)
    - [Task.DatabaseCreate](#bytebase-v1-Task-DatabaseCreate)
    - [Task.DatabaseUpdate](#bytebase-v1-Task-DatabaseUpdate)
    - [Task.ReleaseState](#bytebase-v1-Task-ReleaseState)
    - [Task.ReleaseState.DeletedRevision](#bytebase-v1-Task-ReleaseState-DeletedRevision)
    - [Task.ReleaseState.Range](#bytebase-v1-Task-ReleaseState-Range)
    - [TaskRun](#bytebase-v1-TaskRun)
    - [TaskRun.SchedulerInfo](#bytebase-v1-TaskRun-SchedulerInfo)
    - [TaskRun.SchedulerInfo.WaitingCause](#bytebase-v1-TaskRun-SchedulerInfo-WaitingCause)
    - [TaskRunLog](#bytebase-v1-TaskRunLog)
    - [TaskRunLogEntry](#bytebase-v1-TaskRunLogEntry)
    - [TaskRunLogEntry.CommandExecute](#bytebase-v1-TaskRunLogEntry-CommandExecute)
    - [TaskRunLogEntry.CommandExecute.CommandResponse](#bytebase-v1-TaskRunLogEntry-CommandExecute-CommandResponse)
    - [TaskRunLogEntry.ComputeDiff](#bytebase-v1-TaskRunLogEntry-ComputeDiff)
    - [TaskRunLogEntry.DatabaseSync](#bytebase-v1-TaskRunLogEntry-DatabaseSync)
    - [TaskRunLogEntry.GhostMigration](#bytebase-v1-TaskRunLogEntry-GhostMigration)
    - [TaskRunLogEntry.PriorBackup](#bytebase-v1-TaskRunLogEntry-PriorBackup)
    - [TaskRunLogEntry.PriorBackup.PriorBackupDetail](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail)
    - [TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item)
    - [TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item.Table](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item-Table)
    - [TaskRunLogEntry.ReleaseFileExecute](#bytebase-v1-TaskRunLogEntry-ReleaseFileExecute)
    - [TaskRunLogEntry.RetryInfo](#bytebase-v1-TaskRunLogEntry-RetryInfo)
    - [TaskRunLogEntry.SchemaDump](#bytebase-v1-TaskRunLogEntry-SchemaDump)
    - [TaskRunLogEntry.TransactionControl](#bytebase-v1-TaskRunLogEntry-TransactionControl)
    - [TaskRunSession](#bytebase-v1-TaskRunSession)
    - [TaskRunSession.Postgres](#bytebase-v1-TaskRunSession-Postgres)
    - [TaskRunSession.Postgres.Session](#bytebase-v1-TaskRunSession-Postgres-Session)
  
    - [Task.Status](#bytebase-v1-Task-Status)
    - [Task.Type](#bytebase-v1-Task-Type)
    - [TaskRun.Status](#bytebase-v1-TaskRun-Status)
    - [TaskRunLogEntry.TransactionControl.Type](#bytebase-v1-TaskRunLogEntry-TransactionControl-Type)
    - [TaskRunLogEntry.Type](#bytebase-v1-TaskRunLogEntry-Type)
  
    - [RolloutService](#bytebase-v1-RolloutService)
  
- [v1/query_history_service.proto](#v1_query_history_service-proto)
    - [GetQueryHistoryRequest](#bytebase-v1-GetQueryHistoryRequest)
    - [ListQueryHistoriesRequest](#bytebase-v1-ListQueryHistoriesRequest)
    - [ListQueryHistoriesResponse](#bytebase-v1-ListQueryHistoriesResponse)
    - [QueryHistory](#bytebase-v1-QueryHistory)
    - [SearchQueryHistoriesRequest](#bytebase-v1-SearchQueryHistoriesRequest)
    - [SearchQueryHistoriesResponse](#bytebase-v1-SearchQueryHistoriesResponse)
  
    - [QueryHistory.Type](#bytebase-v1-QueryHistory-Type)
  
    - [QueryHistoryService](#bytebase-v1-QueryHistoryService)
  
- [v1/sql_service.proto](#v1_sql_service-proto)
    - [AdminExecuteRequest](#bytebase-v1-AdminExecuteRequest)
    - [AdminExecuteResponse](#bytebase-v1-AdminExecuteResponse)
    - [Advice](#bytebase-v1-Advice)
    - [ExportRequest](#bytebase-v1-ExportRequest)
    - [ExportResponse](#bytebase-v1-ExportResponse)
    - [MaskingReason](#bytebase-v1-MaskingReason)
    - [QueryOption](#bytebase-v1-QueryOption)
    - [QueryRequest](#bytebase-v1-QueryRequest)
    - [QueryResponse](#bytebase-v1-QueryResponse)
    - [QueryResult](#bytebase-v1-QueryResult)
    - [QueryResult.CommandError](#bytebase-v1-QueryResult-CommandError)
    - [QueryResult.MaskingRefusal](#bytebase-v1-QueryResult-MaskingRefusal)
    - [QueryResult.Message](#bytebase-v1-QueryResult-Message)
    - [QueryResult.PostgresError](#bytebase-v1-QueryResult-PostgresError)
    - [QueryResult.QueryPlan](#bytebase-v1-QueryResult-QueryPlan)
    - [QueryResult.SyntaxError](#bytebase-v1-QueryResult-SyntaxError)
    - [QueryRow](#bytebase-v1-QueryRow)
    - [RowValue](#bytebase-v1-RowValue)
    - [RowValue.Timestamp](#bytebase-v1-RowValue-Timestamp)
    - [RowValue.TimestampTZ](#bytebase-v1-RowValue-TimestampTZ)
  
    - [Advice.Level](#bytebase-v1-Advice-Level)
    - [Advice.RuleType](#bytebase-v1-Advice-RuleType)
    - [QueryOption.ExplainFormat](#bytebase-v1-QueryOption-ExplainFormat)
    - [QueryOption.RedisRunCommandsOn](#bytebase-v1-QueryOption-RedisRunCommandsOn)
    - [QueryResult.CommandError.Type](#bytebase-v1-QueryResult-CommandError-Type)
    - [QueryResult.MaskingRefusal.Reason](#bytebase-v1-QueryResult-MaskingRefusal-Reason)
    - [QueryResult.Message.Level](#bytebase-v1-QueryResult-Message-Level)
  
    - [SQLService](#bytebase-v1-SQLService)
  
- [v1/plan_service.proto](#v1_plan_service-proto)
    - [CancelPlanCheckRunRequest](#bytebase-v1-CancelPlanCheckRunRequest)
    - [CancelPlanCheckRunResponse](#bytebase-v1-CancelPlanCheckRunResponse)
    - [CreatePlanRequest](#bytebase-v1-CreatePlanRequest)
    - [GetPlanCheckRunRequest](#bytebase-v1-GetPlanCheckRunRequest)
    - [GetPlanRequest](#bytebase-v1-GetPlanRequest)
    - [ListPlansRequest](#bytebase-v1-ListPlansRequest)
    - [ListPlansResponse](#bytebase-v1-ListPlansResponse)
    - [Plan](#bytebase-v1-Plan)
    - [Plan.ChangeDatabaseConfig](#bytebase-v1-Plan-ChangeDatabaseConfig)
    - [Plan.CreateDatabaseConfig](#bytebase-v1-Plan-CreateDatabaseConfig)
    - [Plan.PlanCheckRunStatusCountEntry](#bytebase-v1-Plan-PlanCheckRunStatusCountEntry)
    - [Plan.RolloutStageSummary](#bytebase-v1-Plan-RolloutStageSummary)
    - [Plan.Spec](#bytebase-v1-Plan-Spec)
    - [Plan.TaskStatusCount](#bytebase-v1-Plan-TaskStatusCount)
    - [PlanCheckRun](#bytebase-v1-PlanCheckRun)
    - [PlanCheckRun.Result](#bytebase-v1-PlanCheckRun-Result)
    - [PlanCheckRun.Result.SqlReviewReport](#bytebase-v1-PlanCheckRun-Result-SqlReviewReport)
    - [PlanCheckRun.Result.SqlSummaryReport](#bytebase-v1-PlanCheckRun-Result-SqlSummaryReport)
    - [RunPlanChecksRequest](#bytebase-v1-RunPlanChecksRequest)
    - [RunPlanChecksResponse](#bytebase-v1-RunPlanChecksResponse)
    - [UpdatePlanRequest](#bytebase-v1-UpdatePlanRequest)
  
    - [PlanCheckRun.Result.Type](#bytebase-v1-PlanCheckRun-Result-Type)
    - [PlanCheckRun.Status](#bytebase-v1-PlanCheckRun-Status)
  
    - [PlanService](#bytebase-v1-PlanService)
  
- [v1/review_rule.proto](#v1_review_rule-proto)
    - [ReviewRuleType](#bytebase-v1-ReviewRuleType)
  
- [v1/issue_service.proto](#v1_issue_service-proto)
    - [ApprovalFlow](#bytebase-v1-ApprovalFlow)
    - [ApprovalTemplate](#bytebase-v1-ApprovalTemplate)
    - [ApproveIssueRequest](#bytebase-v1-ApproveIssueRequest)
    - [BatchUpdateIssuesStatusRequest](#bytebase-v1-BatchUpdateIssuesStatusRequest)
    - [BatchUpdateIssuesStatusResponse](#bytebase-v1-BatchUpdateIssuesStatusResponse)
    - [CreateIssueCommentRequest](#bytebase-v1-CreateIssueCommentRequest)
    - [CreateIssueRequest](#bytebase-v1-CreateIssueRequest)
    - [GetIssueCommentRequest](#bytebase-v1-GetIssueCommentRequest)
    - [GetIssueRequest](#bytebase-v1-GetIssueRequest)
    - [GetReviewRunRequest](#bytebase-v1-GetReviewRunRequest)
    - [Issue](#bytebase-v1-Issue)
    - [Issue.Approver](#bytebase-v1-Issue-Approver)
    - [IssueComment](#bytebase-v1-IssueComment)
    - [IssueComment.Approval](#bytebase-v1-IssueComment-Approval)
    - [IssueComment.IssueUpdate](#bytebase-v1-IssueComment-IssueUpdate)
    - [IssueComment.PlanUpdate](#bytebase-v1-IssueComment-PlanUpdate)
    - [IssueComment.ReviewMetadata](#bytebase-v1-IssueComment-ReviewMetadata)
    - [IssueComment.ReviewRunCompletion](#bytebase-v1-IssueComment-ReviewRunCompletion)
    - [IssueComment.ReviewSubmission](#bytebase-v1-IssueComment-ReviewSubmission)
    - [ListIssueCommentsRequest](#bytebase-v1-ListIssueCommentsRequest)
    - [ListIssueCommentsResponse](#bytebase-v1-ListIssueCommentsResponse)
    - [ListIssuesRequest](#bytebase-v1-ListIssuesRequest)
    - [ListIssuesResponse](#bytebase-v1-ListIssuesResponse)
    - [RejectIssueRequest](#bytebase-v1-RejectIssueRequest)
    - [RequestIssueRequest](#bytebase-v1-RequestIssueRequest)
    - [RetryIssueApprovalRequest](#bytebase-v1-RetryIssueApprovalRequest)
    - [ReviewRun](#bytebase-v1-ReviewRun)
    - [RoleGrant](#bytebase-v1-RoleGrant)
    - [RunReviewRequest](#bytebase-v1-RunReviewRequest)
    - [SearchIssuesRequest](#bytebase-v1-SearchIssuesRequest)
    - [SearchIssuesResponse](#bytebase-v1-SearchIssuesResponse)
    - [StatementAnchor](#bytebase-v1-StatementAnchor)
    - [UpdateIssueCommentRequest](#bytebase-v1-UpdateIssueCommentRequest)
    - [UpdateIssueRequest](#bytebase-v1-UpdateIssueRequest)
  
    - [Issue.Approver.Status](#bytebase-v1-Issue-Approver-Status)
    - [Issue.Type](#bytebase-v1-Issue-Type)
    - [IssueComment.Approval.Status](#bytebase-v1-IssueComment-Approval-Status)
    - [IssueComment.ReviewMetadata.Priority](#bytebase-v1-IssueComment-ReviewMetadata-Priority)
    - [IssueComment.ThreadState](#bytebase-v1-IssueComment-ThreadState)
    - [ReviewRun.State](#bytebase-v1-ReviewRun-State)
  
    - [IssueService](#bytebase-v1-IssueService)
  
- [v1/setting_service.proto](#v1_setting_service-proto)
    - [AISetting](#bytebase-v1-AISetting)
    - [Algorithm](#bytebase-v1-Algorithm)
    - [Algorithm.FullMask](#bytebase-v1-Algorithm-FullMask)
    - [Algorithm.InnerOuterMask](#bytebase-v1-Algorithm-InnerOuterMask)
    - [Algorithm.MD5Mask](#bytebase-v1-Algorithm-MD5Mask)
    - [Algorithm.RangeMask](#bytebase-v1-Algorithm-RangeMask)
    - [Algorithm.RangeMask.Slice](#bytebase-v1-Algorithm-RangeMask-Slice)
    - [Algorithm.SHA256Mask](#bytebase-v1-Algorithm-SHA256Mask)
    - [Announcement](#bytebase-v1-Announcement)
    - [Announcement.AnnouncementTheme](#bytebase-v1-Announcement-AnnouncementTheme)
    - [AppIMSetting](#bytebase-v1-AppIMSetting)
    - [AppIMSetting.DingTalk](#bytebase-v1-AppIMSetting-DingTalk)
    - [AppIMSetting.Feishu](#bytebase-v1-AppIMSetting-Feishu)
    - [AppIMSetting.IMSetting](#bytebase-v1-AppIMSetting-IMSetting)
    - [AppIMSetting.Lark](#bytebase-v1-AppIMSetting-Lark)
    - [AppIMSetting.Slack](#bytebase-v1-AppIMSetting-Slack)
    - [AppIMSetting.Teams](#bytebase-v1-AppIMSetting-Teams)
    - [AppIMSetting.Wecom](#bytebase-v1-AppIMSetting-Wecom)
    - [DataClassificationSetting](#bytebase-v1-DataClassificationSetting)
    - [DataClassificationSetting.DataClassificationConfig](#bytebase-v1-DataClassificationSetting-DataClassificationConfig)
    - [DataClassificationSetting.DataClassificationConfig.ClassificationEntry](#bytebase-v1-DataClassificationSetting-DataClassificationConfig-ClassificationEntry)
    - [DataClassificationSetting.DataClassificationConfig.DataClassification](#bytebase-v1-DataClassificationSetting-DataClassificationConfig-DataClassification)
    - [DataClassificationSetting.DataClassificationConfig.Level](#bytebase-v1-DataClassificationSetting-DataClassificationConfig-Level)
    - [EmailSetting](#bytebase-v1-EmailSetting)
    - [EmailSetting.SMTPConfig](#bytebase-v1-EmailSetting-SMTPConfig)
    - [EnvironmentSetting](#bytebase-v1-EnvironmentSetting)
    - [EnvironmentSetting.Environment](#bytebase-v1-EnvironmentSetting-Environment)
    - [EnvironmentSetting.Environment.TagsEntry](#bytebase-v1-EnvironmentSetting-Environment-TagsEntry)
    - [ExportSetting](#bytebase-v1-ExportSetting)
    - [GetSettingRequest](#bytebase-v1-GetSettingRequest)
    - [GetSettingResponse](#bytebase-v1-GetSettingResponse)
    - [ListSettingsRequest](#bytebase-v1-ListSettingsRequest)
    - [ListSettingsResponse](#bytebase-v1-ListSettingsResponse)
    - [MCPSetting](#bytebase-v1-MCPSetting)
    - [SQLEditorThemeSetting](#bytebase-v1-SQLEditorThemeSetting)
    - [SQLEditorThemeSetting.TokensEntry](#bytebase-v1-SQLEditorThemeSetting-TokensEntry)
    - [SemanticTypeSetting](#bytebase-v1-SemanticTypeSetting)
    - [SemanticTypeSetting.SemanticType](#bytebase-v1-SemanticTypeSetting-SemanticType)
    - [Setting](#bytebase-v1-Setting)
    - [SettingValue](#bytebase-v1-SettingValue)
    - [SharePointSetting](#bytebase-v1-SharePointSetting)
    - [TestEmailSettingRequest](#bytebase-v1-TestEmailSettingRequest)
    - [TestEmailSettingResponse](#bytebase-v1-TestEmailSettingResponse)
    - [UpdateSettingRequest](#bytebase-v1-UpdateSettingRequest)
    - [WorkspaceApprovalSetting](#bytebase-v1-WorkspaceApprovalSetting)
    - [WorkspaceApprovalSetting.Rule](#bytebase-v1-WorkspaceApprovalSetting-Rule)
    - [WorkspaceProfileSetting](#bytebase-v1-WorkspaceProfileSetting)
    - [WorkspaceProfileSetting.PasswordRestriction](#bytebase-v1-WorkspaceProfileSetting-PasswordRestriction)
  
    - [AISetting.Provider](#bytebase-v1-AISetting-Provider)
    - [Algorithm.InnerOuterMask.MaskType](#bytebase-v1-Algorithm-InnerOuterMask-MaskType)
    - [DatabaseChangeMode](#bytebase-v1-DatabaseChangeMode)
    - [EmailSetting.SMTPConfig.Authentication](#bytebase-v1-EmailSetting-SMTPConfig-Authentication)
    - [EmailSetting.SMTPConfig.Encryption](#bytebase-v1-EmailSetting-SMTPConfig-Encryption)
    - [EmailSetting.Type](#bytebase-v1-EmailSetting-Type)
    - [MCPSetting.Capability](#bytebase-v1-MCPSetting-Capability)
    - [MCPSetting.ProjectScope](#bytebase-v1-MCPSetting-ProjectScope)
    - [Setting.SettingName](#bytebase-v1-Setting-SettingName)
    - [WorkspaceApprovalSetting.Rule.Source](#bytebase-v1-WorkspaceApprovalSetting-Rule-Source)
  
    - [SettingService](#bytebase-v1-SettingService)
  
- [v1/actuator_service.proto](#v1_actuator_service-proto)
    - [ActuatorInfo](#bytebase-v1-ActuatorInfo)
    - [GetActuatorInfoRequest](#bytebase-v1-GetActuatorInfoRequest)
    - [SampleInfo](#bytebase-v1-SampleInfo)
    - [SampleInfo.Instance](#bytebase-v1-SampleInfo-Instance)
  
    - [ActuatorService](#bytebase-v1-ActuatorService)
  
- [v1/ai_service.proto](#v1_ai_service-proto)
    - [AIChatMessage](#bytebase-v1-AIChatMessage)
    - [AIChatRequest](#bytebase-v1-AIChatRequest)
    - [AIChatResponse](#bytebase-v1-AIChatResponse)
    - [AIChatToolCall](#bytebase-v1-AIChatToolCall)
    - [AIChatToolDefinition](#bytebase-v1-AIChatToolDefinition)
    - [AIChatUsage](#bytebase-v1-AIChatUsage)
  
    - [AIChatMessageRole](#bytebase-v1-AIChatMessageRole)
    - [AIChatResponse.StopReason](#bytebase-v1-AIChatResponse-StopReason)
  
    - [AIService](#bytebase-v1-AIService)
  
- [v1/iam_policy.proto](#v1_iam_policy-proto)
    - [Binding](#bytebase-v1-Binding)
    - [BindingDelta](#bytebase-v1-BindingDelta)
    - [GetIamPolicyRequest](#bytebase-v1-GetIamPolicyRequest)
    - [IamPolicy](#bytebase-v1-IamPolicy)
    - [PolicyDelta](#bytebase-v1-PolicyDelta)
    - [SetIamPolicyRequest](#bytebase-v1-SetIamPolicyRequest)
  
    - [BindingDelta.Action](#bytebase-v1-BindingDelta-Action)
  
- [v1/audit_log_service.proto](#v1_audit_log_service-proto)
    - [AuditData](#bytebase-v1-AuditData)
    - [AuditLog](#bytebase-v1-AuditLog)
    - [ExportAuditLogsRequest](#bytebase-v1-ExportAuditLogsRequest)
    - [ExportAuditLogsResponse](#bytebase-v1-ExportAuditLogsResponse)
    - [FederatedIdentity](#bytebase-v1-FederatedIdentity)
    - [MCPDelegation](#bytebase-v1-MCPDelegation)
    - [RequestMetadata](#bytebase-v1-RequestMetadata)
    - [SearchAuditLogsRequest](#bytebase-v1-SearchAuditLogsRequest)
    - [SearchAuditLogsResponse](#bytebase-v1-SearchAuditLogsResponse)
  
    - [AuditLog.Severity](#bytebase-v1-AuditLog-Severity)
  
    - [AuditLogService](#bytebase-v1-AuditLogService)
  
- [v1/idp_service.proto](#v1_idp_service-proto)
    - [CreateIdentityProviderRequest](#bytebase-v1-CreateIdentityProviderRequest)
    - [DeleteIdentityProviderRequest](#bytebase-v1-DeleteIdentityProviderRequest)
    - [FieldMapping](#bytebase-v1-FieldMapping)
    - [GetIdentityProviderRequest](#bytebase-v1-GetIdentityProviderRequest)
    - [IdentityProvider](#bytebase-v1-IdentityProvider)
    - [IdentityProviderConfig](#bytebase-v1-IdentityProviderConfig)
    - [LDAPIdentityProviderConfig](#bytebase-v1-LDAPIdentityProviderConfig)
    - [LDAPIdentityProviderTestRequestContext](#bytebase-v1-LDAPIdentityProviderTestRequestContext)
    - [ListIdentityProvidersRequest](#bytebase-v1-ListIdentityProvidersRequest)
    - [ListIdentityProvidersResponse](#bytebase-v1-ListIdentityProvidersResponse)
    - [OAuth2IdentityProviderConfig](#bytebase-v1-OAuth2IdentityProviderConfig)
    - [OAuth2IdentityProviderTestRequestContext](#bytebase-v1-OAuth2IdentityProviderTestRequestContext)
    - [OIDCIdentityProviderConfig](#bytebase-v1-OIDCIdentityProviderConfig)
    - [OIDCIdentityProviderTestRequestContext](#bytebase-v1-OIDCIdentityProviderTestRequestContext)
    - [TestIdentityProviderRequest](#bytebase-v1-TestIdentityProviderRequest)
    - [TestIdentityProviderResponse](#bytebase-v1-TestIdentityProviderResponse)
    - [TestIdentityProviderResponse.ClaimsEntry](#bytebase-v1-TestIdentityProviderResponse-ClaimsEntry)
    - [TestIdentityProviderResponse.UserInfoEntry](#bytebase-v1-TestIdentityProviderResponse-UserInfoEntry)
    - [UpdateIdentityProviderRequest](#bytebase-v1-UpdateIdentityProviderRequest)
  
    - [IdentityProviderType](#bytebase-v1-IdentityProviderType)
    - [LDAPIdentityProviderConfig.SecurityProtocol](#bytebase-v1-LDAPIdentityProviderConfig-SecurityProtocol)
    - [OAuth2AuthStyle](#bytebase-v1-OAuth2AuthStyle)
  
    - [IdentityProviderService](#bytebase-v1-IdentityProviderService)
  
- [v1/user_service.proto](#v1_user_service-proto)
    - [BatchGetUsersRequest](#bytebase-v1-BatchGetUsersRequest)
    - [BatchGetUsersResponse](#bytebase-v1-BatchGetUsersResponse)
    - [ChangePasswordRequest](#bytebase-v1-ChangePasswordRequest)
    - [ConfirmRecoveryCodesRequest](#bytebase-v1-ConfirmRecoveryCodesRequest)
    - [CreateUserRequest](#bytebase-v1-CreateUserRequest)
    - [CredentialProof](#bytebase-v1-CredentialProof)
    - [DeleteUserRequest](#bytebase-v1-DeleteUserRequest)
    - [DisableMFARequest](#bytebase-v1-DisableMFARequest)
    - [EnableMFARequest](#bytebase-v1-EnableMFARequest)
    - [GetUserRequest](#bytebase-v1-GetUserRequest)
    - [ListUsersRequest](#bytebase-v1-ListUsersRequest)
    - [ListUsersResponse](#bytebase-v1-ListUsersResponse)
    - [RegenerateRecoveryCodesRequest](#bytebase-v1-RegenerateRecoveryCodesRequest)
    - [RegenerateRecoveryCodesResponse](#bytebase-v1-RegenerateRecoveryCodesResponse)
    - [RequestReauthCodeRequest](#bytebase-v1-RequestReauthCodeRequest)
    - [StartMFAEnrollmentRequest](#bytebase-v1-StartMFAEnrollmentRequest)
    - [StartMFAEnrollmentResponse](#bytebase-v1-StartMFAEnrollmentResponse)
    - [UndeleteUserRequest](#bytebase-v1-UndeleteUserRequest)
    - [UpdateEmailRequest](#bytebase-v1-UpdateEmailRequest)
    - [UpdateUserRequest](#bytebase-v1-UpdateUserRequest)
    - [User](#bytebase-v1-User)
    - [User.Profile](#bytebase-v1-User-Profile)
  
    - [UserService](#bytebase-v1-UserService)
  
- [v1/auth_service.proto](#v1_auth_service-proto)
    - [AuthenticationInfo](#bytebase-v1-AuthenticationInfo)
    - [AuthorizationRequest](#bytebase-v1-AuthorizationRequest)
    - [ExchangeTokenRequest](#bytebase-v1-ExchangeTokenRequest)
    - [ExchangeTokenResponse](#bytebase-v1-ExchangeTokenResponse)
    - [GetAuthenticationInfoRequest](#bytebase-v1-GetAuthenticationInfoRequest)
    - [IdentityProviderContext](#bytebase-v1-IdentityProviderContext)
    - [LoginIdentityProvider](#bytebase-v1-LoginIdentityProvider)
    - [LoginRequest](#bytebase-v1-LoginRequest)
    - [LoginResponse](#bytebase-v1-LoginResponse)
    - [LogoutRequest](#bytebase-v1-LogoutRequest)
    - [OAuth2IdentityProviderContext](#bytebase-v1-OAuth2IdentityProviderContext)
    - [OIDCIdentityProviderContext](#bytebase-v1-OIDCIdentityProviderContext)
    - [RefreshRequest](#bytebase-v1-RefreshRequest)
    - [RefreshResponse](#bytebase-v1-RefreshResponse)
    - [ReportActivityRequest](#bytebase-v1-ReportActivityRequest)
    - [RequestPasswordResetRequest](#bytebase-v1-RequestPasswordResetRequest)
    - [ResetPasswordRequest](#bytebase-v1-ResetPasswordRequest)
    - [Restriction](#bytebase-v1-Restriction)
    - [SendEmailLoginCodeRequest](#bytebase-v1-SendEmailLoginCodeRequest)
    - [SignupRequest](#bytebase-v1-SignupRequest)
    - [SwitchWorkspaceRequest](#bytebase-v1-SwitchWorkspaceRequest)
  
    - [AuthService](#bytebase-v1-AuthService)
  
- [v1/cel_service.proto](#v1_cel_service-proto)
    - [BatchDeparseRequest](#bytebase-v1-BatchDeparseRequest)
    - [BatchDeparseResponse](#bytebase-v1-BatchDeparseResponse)
    - [BatchParseRequest](#bytebase-v1-BatchParseRequest)
    - [BatchParseResponse](#bytebase-v1-BatchParseResponse)
  
    - [CelService](#bytebase-v1-CelService)
  
- [v1/changelog_service.proto](#v1_changelog_service-proto)
    - [Changelog](#bytebase-v1-Changelog)
    - [GetChangelogRequest](#bytebase-v1-GetChangelogRequest)
    - [ListChangelogsRequest](#bytebase-v1-ListChangelogsRequest)
    - [ListChangelogsResponse](#bytebase-v1-ListChangelogsResponse)
  
    - [Changelog.Status](#bytebase-v1-Changelog-Status)
    - [ChangelogView](#bytebase-v1-ChangelogView)
  
    - [ChangelogService](#bytebase-v1-ChangelogService)
  
- [v1/database_catalog_service.proto](#v1_database_catalog_service-proto)
    - [ColumnCatalog](#bytebase-v1-ColumnCatalog)
    - [DatabaseCatalog](#bytebase-v1-DatabaseCatalog)
    - [GetDatabaseCatalogRequest](#bytebase-v1-GetDatabaseCatalogRequest)
    - [ObjectSchema](#bytebase-v1-ObjectSchema)
    - [ObjectSchema.ArrayKind](#bytebase-v1-ObjectSchema-ArrayKind)
    - [ObjectSchema.StructKind](#bytebase-v1-ObjectSchema-StructKind)
    - [ObjectSchema.StructKind.PropertiesEntry](#bytebase-v1-ObjectSchema-StructKind-PropertiesEntry)
    - [SchemaCatalog](#bytebase-v1-SchemaCatalog)
    - [TableCatalog](#bytebase-v1-TableCatalog)
    - [TableCatalog.Columns](#bytebase-v1-TableCatalog-Columns)
    - [UpdateDatabaseCatalogRequest](#bytebase-v1-UpdateDatabaseCatalogRequest)
  
    - [ObjectSchema.Type](#bytebase-v1-ObjectSchema-Type)
  
    - [DatabaseCatalogService](#bytebase-v1-DatabaseCatalogService)
  
- [v1/database_group_service.proto](#v1_database_group_service-proto)
    - [CreateDatabaseGroupRequest](#bytebase-v1-CreateDatabaseGroupRequest)
    - [DatabaseGroup](#bytebase-v1-DatabaseGroup)
    - [DatabaseGroup.Database](#bytebase-v1-DatabaseGroup-Database)
    - [DeleteDatabaseGroupRequest](#bytebase-v1-DeleteDatabaseGroupRequest)
    - [GetDatabaseGroupRequest](#bytebase-v1-GetDatabaseGroupRequest)
    - [ListDatabaseGroupsRequest](#bytebase-v1-ListDatabaseGroupsRequest)
    - [ListDatabaseGroupsResponse](#bytebase-v1-ListDatabaseGroupsResponse)
    - [UpdateDatabaseGroupRequest](#bytebase-v1-UpdateDatabaseGroupRequest)
  
    - [DatabaseGroupView](#bytebase-v1-DatabaseGroupView)
  
    - [DatabaseGroupService](#bytebase-v1-DatabaseGroupService)
  
- [v1/instance_role_service.proto](#v1_instance_role_service-proto)
    - [InstanceRole](#bytebase-v1-InstanceRole)
    - [ListInstanceRolesRequest](#bytebase-v1-ListInstanceRolesRequest)
    - [ListInstanceRolesResponse](#bytebase-v1-ListInstanceRolesResponse)
  
    - [InstanceRoleService](#bytebase-v1-InstanceRoleService)
  
- [v1/instance_service.proto](#v1_instance_service-proto)
    - [AddDataSourceRequest](#bytebase-v1-AddDataSourceRequest)
    - [BatchSyncInstancesRequest](#bytebase-v1-BatchSyncInstancesRequest)
    - [BatchSyncInstancesResponse](#bytebase-v1-BatchSyncInstancesResponse)
    - [BatchUpdateInstancesRequest](#bytebase-v1-BatchUpdateInstancesRequest)
    - [BatchUpdateInstancesResponse](#bytebase-v1-BatchUpdateInstancesResponse)
    - [CreateInstanceRequest](#bytebase-v1-CreateInstanceRequest)
    - [DataSource](#bytebase-v1-DataSource)
    - [DataSource.AWSCredential](#bytebase-v1-DataSource-AWSCredential)
    - [DataSource.Address](#bytebase-v1-DataSource-Address)
    - [DataSource.AzureCredential](#bytebase-v1-DataSource-AzureCredential)
    - [DataSource.ExtraConnectionParametersEntry](#bytebase-v1-DataSource-ExtraConnectionParametersEntry)
    - [DataSource.GCPCredential](#bytebase-v1-DataSource-GCPCredential)
    - [DataSourceExternalSecret](#bytebase-v1-DataSourceExternalSecret)
    - [DataSourceExternalSecret.AppRoleAuthOption](#bytebase-v1-DataSourceExternalSecret-AppRoleAuthOption)
    - [DeleteInstanceRequest](#bytebase-v1-DeleteInstanceRequest)
    - [DiscoverNeonBranchesRequest](#bytebase-v1-DiscoverNeonBranchesRequest)
    - [DiscoverNeonBranchesResponse](#bytebase-v1-DiscoverNeonBranchesResponse)
    - [GetInstanceRequest](#bytebase-v1-GetInstanceRequest)
    - [ImportInstancesRequest](#bytebase-v1-ImportInstancesRequest)
    - [ImportInstancesResponse](#bytebase-v1-ImportInstancesResponse)
    - [Instance](#bytebase-v1-Instance)
    - [Instance.LabelsEntry](#bytebase-v1-Instance-LabelsEntry)
    - [InstanceImport](#bytebase-v1-InstanceImport)
    - [InstanceImportFailure](#bytebase-v1-InstanceImportFailure)
    - [InstanceImportResult](#bytebase-v1-InstanceImportResult)
    - [InstanceResource](#bytebase-v1-InstanceResource)
    - [KerberosConfig](#bytebase-v1-KerberosConfig)
    - [ListInstanceDatabaseRequest](#bytebase-v1-ListInstanceDatabaseRequest)
    - [ListInstanceDatabaseResponse](#bytebase-v1-ListInstanceDatabaseResponse)
    - [ListInstancesRequest](#bytebase-v1-ListInstancesRequest)
    - [ListInstancesResponse](#bytebase-v1-ListInstancesResponse)
    - [NeonBranch](#bytebase-v1-NeonBranch)
    - [NeonBranchSource](#bytebase-v1-NeonBranchSource)
    - [NeonCredential](#bytebase-v1-NeonCredential)
    - [NeonDatabase](#bytebase-v1-NeonDatabase)
    - [NeonProjectDiscoveryFailure](#bytebase-v1-NeonProjectDiscoveryFailure)
    - [PrepareSampleProjectInstanceRequest](#bytebase-v1-PrepareSampleProjectInstanceRequest)
    - [RemoveDataSourceRequest](#bytebase-v1-RemoveDataSourceRequest)
    - [SASLConfig](#bytebase-v1-SASLConfig)
    - [SyncDatabases](#bytebase-v1-SyncDatabases)
    - [SyncInstanceRequest](#bytebase-v1-SyncInstanceRequest)
    - [SyncInstanceResponse](#bytebase-v1-SyncInstanceResponse)
    - [UndeleteInstanceRequest](#bytebase-v1-UndeleteInstanceRequest)
    - [UpdateDataSourceRequest](#bytebase-v1-UpdateDataSourceRequest)
    - [UpdateInstanceRequest](#bytebase-v1-UpdateInstanceRequest)
  
    - [DataSource.AuthenticationType](#bytebase-v1-DataSource-AuthenticationType)
    - [DataSource.CloudSQLIPType](#bytebase-v1-DataSource-CloudSQLIPType)
    - [DataSource.RedisType](#bytebase-v1-DataSource-RedisType)
    - [DataSourceExternalSecret.AppRoleAuthOption.SecretType](#bytebase-v1-DataSourceExternalSecret-AppRoleAuthOption-SecretType)
    - [DataSourceExternalSecret.AuthType](#bytebase-v1-DataSourceExternalSecret-AuthType)
    - [DataSourceExternalSecret.SecretType](#bytebase-v1-DataSourceExternalSecret-SecretType)
    - [DataSourceExternalSecret.TokenType](#bytebase-v1-DataSourceExternalSecret-TokenType)
    - [DataSourceType](#bytebase-v1-DataSourceType)
    - [InstanceImportFailure.CreationOutcome](#bytebase-v1-InstanceImportFailure-CreationOutcome)
    - [Vendor](#bytebase-v1-Vendor)
  
    - [InstanceService](#bytebase-v1-InstanceService)
  
- [v1/database_service.proto](#v1_database_service-proto)
    - [BatchGetDatabasesRequest](#bytebase-v1-BatchGetDatabasesRequest)
    - [BatchGetDatabasesResponse](#bytebase-v1-BatchGetDatabasesResponse)
    - [BatchSyncDatabasesRequest](#bytebase-v1-BatchSyncDatabasesRequest)
    - [BatchSyncDatabasesResponse](#bytebase-v1-BatchSyncDatabasesResponse)
    - [BatchUpdateDatabasesRequest](#bytebase-v1-BatchUpdateDatabasesRequest)
    - [BatchUpdateDatabasesResponse](#bytebase-v1-BatchUpdateDatabasesResponse)
    - [BoundingBox](#bytebase-v1-BoundingBox)
    - [CheckConstraintMetadata](#bytebase-v1-CheckConstraintMetadata)
    - [CollationMetadata](#bytebase-v1-CollationMetadata)
    - [ColumnFamilyMetadata](#bytebase-v1-ColumnFamilyMetadata)
    - [ColumnMetadata](#bytebase-v1-ColumnMetadata)
    - [CompositeTypeAttribute](#bytebase-v1-CompositeTypeAttribute)
    - [CompositeTypeMetadata](#bytebase-v1-CompositeTypeMetadata)
    - [Database](#bytebase-v1-Database)
    - [Database.LabelsEntry](#bytebase-v1-Database-LabelsEntry)
    - [DatabaseMetadata](#bytebase-v1-DatabaseMetadata)
    - [DatabaseSDLSchema](#bytebase-v1-DatabaseSDLSchema)
    - [DatabaseSchema](#bytebase-v1-DatabaseSchema)
    - [DependencyColumn](#bytebase-v1-DependencyColumn)
    - [DependencyTable](#bytebase-v1-DependencyTable)
    - [DiffMetadataRequest](#bytebase-v1-DiffMetadataRequest)
    - [DiffMetadataResponse](#bytebase-v1-DiffMetadataResponse)
    - [DiffSchemaRequest](#bytebase-v1-DiffSchemaRequest)
    - [DiffSchemaResponse](#bytebase-v1-DiffSchemaResponse)
    - [DimensionConstraint](#bytebase-v1-DimensionConstraint)
    - [DimensionalConfig](#bytebase-v1-DimensionalConfig)
    - [DomainMetadata](#bytebase-v1-DomainMetadata)
    - [EnumTypeMetadata](#bytebase-v1-EnumTypeMetadata)
    - [EventMetadata](#bytebase-v1-EventMetadata)
    - [EventTriggerMetadata](#bytebase-v1-EventTriggerMetadata)
    - [ExcludeConstraintMetadata](#bytebase-v1-ExcludeConstraintMetadata)
    - [ExtensionMetadata](#bytebase-v1-ExtensionMetadata)
    - [ExternalTableMetadata](#bytebase-v1-ExternalTableMetadata)
    - [ForeignDataWrapperMetadata](#bytebase-v1-ForeignDataWrapperMetadata)
    - [ForeignKeyMetadata](#bytebase-v1-ForeignKeyMetadata)
    - [ForeignServerMetadata](#bytebase-v1-ForeignServerMetadata)
    - [FunctionMetadata](#bytebase-v1-FunctionMetadata)
    - [GenerationMetadata](#bytebase-v1-GenerationMetadata)
    - [GetDatabaseMetadataRequest](#bytebase-v1-GetDatabaseMetadataRequest)
    - [GetDatabaseRequest](#bytebase-v1-GetDatabaseRequest)
    - [GetDatabaseSDLSchemaRequest](#bytebase-v1-GetDatabaseSDLSchemaRequest)
    - [GetDatabaseSchemaRequest](#bytebase-v1-GetDatabaseSchemaRequest)
    - [GetSchemaStringRequest](#bytebase-v1-GetSchemaStringRequest)
    - [GetSchemaStringResponse](#bytebase-v1-GetSchemaStringResponse)
    - [GridLevel](#bytebase-v1-GridLevel)
    - [IndexConstraintMetadata](#bytebase-v1-IndexConstraintMetadata)
    - [IndexMetadata](#bytebase-v1-IndexMetadata)
    - [IndexMetadata.ParserPropertiesEntry](#bytebase-v1-IndexMetadata-ParserPropertiesEntry)
    - [LinkedDatabaseMetadata](#bytebase-v1-LinkedDatabaseMetadata)
    - [ListDatabasesRequest](#bytebase-v1-ListDatabasesRequest)
    - [ListDatabasesResponse](#bytebase-v1-ListDatabasesResponse)
    - [MaterializedViewMetadata](#bytebase-v1-MaterializedViewMetadata)
    - [MongoDBViewMetadata](#bytebase-v1-MongoDBViewMetadata)
    - [NotNullConstraintMetadata](#bytebase-v1-NotNullConstraintMetadata)
    - [ObjectMetadata](#bytebase-v1-ObjectMetadata)
    - [PackageBodyMetadata](#bytebase-v1-PackageBodyMetadata)
    - [PackageMetadata](#bytebase-v1-PackageMetadata)
    - [PeriodMetadata](#bytebase-v1-PeriodMetadata)
    - [PolicyMetadata](#bytebase-v1-PolicyMetadata)
    - [ProcedureMetadata](#bytebase-v1-ProcedureMetadata)
    - [RangeTypeMetadata](#bytebase-v1-RangeTypeMetadata)
    - [RuleMetadata](#bytebase-v1-RuleMetadata)
    - [SchemaIndexMetadata](#bytebase-v1-SchemaIndexMetadata)
    - [SchemaMetadata](#bytebase-v1-SchemaMetadata)
    - [SearchDatabasesRequest](#bytebase-v1-SearchDatabasesRequest)
    - [SearchDatabasesResponse](#bytebase-v1-SearchDatabasesResponse)
    - [SequenceMetadata](#bytebase-v1-SequenceMetadata)
    - [SpatialIndexConfig](#bytebase-v1-SpatialIndexConfig)
    - [SpatialIndexConfig.EngineSpecificEntry](#bytebase-v1-SpatialIndexConfig-EngineSpecificEntry)
    - [StorageConfig](#bytebase-v1-StorageConfig)
    - [StreamMetadata](#bytebase-v1-StreamMetadata)
    - [SyncDatabaseRequest](#bytebase-v1-SyncDatabaseRequest)
    - [SyncDatabaseResponse](#bytebase-v1-SyncDatabaseResponse)
    - [SynonymMetadata](#bytebase-v1-SynonymMetadata)
    - [SystemTimeMetadata](#bytebase-v1-SystemTimeMetadata)
    - [TableMetadata](#bytebase-v1-TableMetadata)
    - [TablePartitionMetadata](#bytebase-v1-TablePartitionMetadata)
    - [TaskMetadata](#bytebase-v1-TaskMetadata)
    - [TessellationConfig](#bytebase-v1-TessellationConfig)
    - [TriggerMetadata](#bytebase-v1-TriggerMetadata)
    - [UpdateDatabaseRequest](#bytebase-v1-UpdateDatabaseRequest)
    - [UserDefinedTypeMetadata](#bytebase-v1-UserDefinedTypeMetadata)
    - [ViewMetadata](#bytebase-v1-ViewMetadata)
  
    - [ColumnMetadata.IdentityGeneration](#bytebase-v1-ColumnMetadata-IdentityGeneration)
    - [EventMetadata.Status](#bytebase-v1-EventMetadata-Status)
    - [GenerationMetadata.Type](#bytebase-v1-GenerationMetadata-Type)
    - [GetDatabaseSDLSchemaRequest.SDLFormat](#bytebase-v1-GetDatabaseSDLSchemaRequest-SDLFormat)
    - [GetSchemaStringRequest.ObjectType](#bytebase-v1-GetSchemaStringRequest-ObjectType)
    - [StreamMetadata.Mode](#bytebase-v1-StreamMetadata-Mode)
    - [StreamMetadata.Type](#bytebase-v1-StreamMetadata-Type)
    - [SyncStatus](#bytebase-v1-SyncStatus)
    - [TablePartitionMetadata.Type](#bytebase-v1-TablePartitionMetadata-Type)
    - [TaskMetadata.State](#bytebase-v1-TaskMetadata-State)
  
    - [DatabaseService](#bytebase-v1-DatabaseService)
  
- [v1/group_service.proto](#v1_group_service-proto)
    - [BatchGetGroupsRequest](#bytebase-v1-BatchGetGroupsRequest)
    - [BatchGetGroupsResponse](#bytebase-v1-BatchGetGroupsResponse)
    - [CreateGroupRequest](#bytebase-v1-CreateGroupRequest)
    - [DeleteGroupRequest](#bytebase-v1-DeleteGroupRequest)
    - [GetGroupRequest](#bytebase-v1-GetGroupRequest)
    - [Group](#bytebase-v1-Group)
    - [GroupMember](#bytebase-v1-GroupMember)
    - [ListGroupsRequest](#bytebase-v1-ListGroupsRequest)
    - [ListGroupsResponse](#bytebase-v1-ListGroupsResponse)
    - [SearchGroupsRequest](#bytebase-v1-SearchGroupsRequest)
    - [SearchGroupsResponse](#bytebase-v1-SearchGroupsResponse)
    - [UpdateGroupRequest](#bytebase-v1-UpdateGroupRequest)
  
    - [GroupMember.Role](#bytebase-v1-GroupMember-Role)
  
    - [GroupService](#bytebase-v1-GroupService)
  
- [v1/org_policy_service.proto](#v1_org_policy_service-proto)
    - [CreatePolicyRequest](#bytebase-v1-CreatePolicyRequest)
    - [DeletePolicyRequest](#bytebase-v1-DeletePolicyRequest)
    - [GetPolicyRequest](#bytebase-v1-GetPolicyRequest)
    - [ListPoliciesRequest](#bytebase-v1-ListPoliciesRequest)
    - [ListPoliciesResponse](#bytebase-v1-ListPoliciesResponse)
    - [MaskingExemptionPolicy](#bytebase-v1-MaskingExemptionPolicy)
    - [MaskingExemptionPolicy.Exemption](#bytebase-v1-MaskingExemptionPolicy-Exemption)
    - [MaskingRulePolicy](#bytebase-v1-MaskingRulePolicy)
    - [MaskingRulePolicy.MaskingRule](#bytebase-v1-MaskingRulePolicy-MaskingRule)
    - [Policy](#bytebase-v1-Policy)
    - [QueryDataPolicy](#bytebase-v1-QueryDataPolicy)
    - [ReviewAIPolicy](#bytebase-v1-ReviewAIPolicy)
    - [ReviewRulePolicy](#bytebase-v1-ReviewRulePolicy)
    - [RolloutPolicy](#bytebase-v1-RolloutPolicy)
    - [TagPolicy](#bytebase-v1-TagPolicy)
    - [TagPolicy.TagsEntry](#bytebase-v1-TagPolicy-TagsEntry)
    - [UpdatePolicyRequest](#bytebase-v1-UpdatePolicyRequest)
  
    - [PolicyResourceType](#bytebase-v1-PolicyResourceType)
    - [PolicyType](#bytebase-v1-PolicyType)
  
    - [OrgPolicyService](#bytebase-v1-OrgPolicyService)
  
- [v1/project_service.proto](#v1_project_service-proto)
    - [Activity](#bytebase-v1-Activity)
    - [AddWebhookRequest](#bytebase-v1-AddWebhookRequest)
    - [BatchDeleteProjectsRequest](#bytebase-v1-BatchDeleteProjectsRequest)
    - [BatchGetProjectsRequest](#bytebase-v1-BatchGetProjectsRequest)
    - [BatchGetProjectsResponse](#bytebase-v1-BatchGetProjectsResponse)
    - [CreateProjectRequest](#bytebase-v1-CreateProjectRequest)
    - [DeleteProjectRequest](#bytebase-v1-DeleteProjectRequest)
    - [GetProjectRequest](#bytebase-v1-GetProjectRequest)
    - [Label](#bytebase-v1-Label)
    - [ListProjectsRequest](#bytebase-v1-ListProjectsRequest)
    - [ListProjectsResponse](#bytebase-v1-ListProjectsResponse)
    - [Project](#bytebase-v1-Project)
    - [Project.ExecutionRetryPolicy](#bytebase-v1-Project-ExecutionRetryPolicy)
    - [Project.ExportSetting](#bytebase-v1-Project-ExportSetting)
    - [Project.LabelsEntry](#bytebase-v1-Project-LabelsEntry)
    - [RemoveWebhookRequest](#bytebase-v1-RemoveWebhookRequest)
    - [SearchProjectsRequest](#bytebase-v1-SearchProjectsRequest)
    - [SearchProjectsResponse](#bytebase-v1-SearchProjectsResponse)
    - [SharePointDestination](#bytebase-v1-SharePointDestination)
    - [TestWebhookRequest](#bytebase-v1-TestWebhookRequest)
    - [TestWebhookResponse](#bytebase-v1-TestWebhookResponse)
    - [UndeleteProjectRequest](#bytebase-v1-UndeleteProjectRequest)
    - [UpdateProjectRequest](#bytebase-v1-UpdateProjectRequest)
    - [UpdateWebhookRequest](#bytebase-v1-UpdateWebhookRequest)
    - [Webhook](#bytebase-v1-Webhook)
  
    - [Activity.Type](#bytebase-v1-Activity-Type)
  
    - [ProjectService](#bytebase-v1-ProjectService)
  
- [v1/release_service.proto](#v1_release_service-proto)
    - [CheckReleaseRequest](#bytebase-v1-CheckReleaseRequest)
    - [CheckReleaseResponse](#bytebase-v1-CheckReleaseResponse)
    - [CheckReleaseResponse.CheckResult](#bytebase-v1-CheckReleaseResponse-CheckResult)
    - [CreateReleaseRequest](#bytebase-v1-CreateReleaseRequest)
    - [DeleteReleaseRequest](#bytebase-v1-DeleteReleaseRequest)
    - [GetReleaseRequest](#bytebase-v1-GetReleaseRequest)
    - [ListReleaseCategoriesRequest](#bytebase-v1-ListReleaseCategoriesRequest)
    - [ListReleaseCategoriesResponse](#bytebase-v1-ListReleaseCategoriesResponse)
    - [ListReleasesRequest](#bytebase-v1-ListReleasesRequest)
    - [ListReleasesResponse](#bytebase-v1-ListReleasesResponse)
    - [Release](#bytebase-v1-Release)
    - [Release.File](#bytebase-v1-Release-File)
    - [Release.VCSSource](#bytebase-v1-Release-VCSSource)
    - [Release.VCSSource.PullRequest](#bytebase-v1-Release-VCSSource-PullRequest)
    - [UndeleteReleaseRequest](#bytebase-v1-UndeleteReleaseRequest)
    - [UpdateReleaseRequest](#bytebase-v1-UpdateReleaseRequest)
    - [VCSUser](#bytebase-v1-VCSUser)
  
    - [Release.Type](#bytebase-v1-Release-Type)
  
    - [ReleaseService](#bytebase-v1-ReleaseService)
  
- [v1/review_config_service.proto](#v1_review_config_service-proto)
    - [CreateReviewConfigRequest](#bytebase-v1-CreateReviewConfigRequest)
    - [DeleteReviewConfigRequest](#bytebase-v1-DeleteReviewConfigRequest)
    - [GetReviewConfigRequest](#bytebase-v1-GetReviewConfigRequest)
    - [ListReviewConfigsRequest](#bytebase-v1-ListReviewConfigsRequest)
    - [ListReviewConfigsResponse](#bytebase-v1-ListReviewConfigsResponse)
    - [ReviewConfig](#bytebase-v1-ReviewConfig)
    - [SQLReviewRule](#bytebase-v1-SQLReviewRule)
    - [SQLReviewRule.CommentConventionRulePayload](#bytebase-v1-SQLReviewRule-CommentConventionRulePayload)
    - [SQLReviewRule.NamingCaseRulePayload](#bytebase-v1-SQLReviewRule-NamingCaseRulePayload)
    - [SQLReviewRule.NamingRulePayload](#bytebase-v1-SQLReviewRule-NamingRulePayload)
    - [SQLReviewRule.NumberRulePayload](#bytebase-v1-SQLReviewRule-NumberRulePayload)
    - [SQLReviewRule.StringArrayRulePayload](#bytebase-v1-SQLReviewRule-StringArrayRulePayload)
    - [SQLReviewRule.StringRulePayload](#bytebase-v1-SQLReviewRule-StringRulePayload)
    - [UpdateReviewConfigRequest](#bytebase-v1-UpdateReviewConfigRequest)
  
    - [SQLReviewRule.Level](#bytebase-v1-SQLReviewRule-Level)
    - [SQLReviewRule.Type](#bytebase-v1-SQLReviewRule-Type)
  
    - [ReviewConfigService](#bytebase-v1-ReviewConfigService)
  
- [v1/revision_service.proto](#v1_revision_service-proto)
    - [BatchCreateRevisionsRequest](#bytebase-v1-BatchCreateRevisionsRequest)
    - [BatchCreateRevisionsResponse](#bytebase-v1-BatchCreateRevisionsResponse)
    - [CreateRevisionRequest](#bytebase-v1-CreateRevisionRequest)
    - [DeleteRevisionRequest](#bytebase-v1-DeleteRevisionRequest)
    - [GetRevisionRequest](#bytebase-v1-GetRevisionRequest)
    - [ListRevisionsRequest](#bytebase-v1-ListRevisionsRequest)
    - [ListRevisionsResponse](#bytebase-v1-ListRevisionsResponse)
    - [Revision](#bytebase-v1-Revision)
  
    - [Revision.Type](#bytebase-v1-Revision-Type)
  
    - [RevisionService](#bytebase-v1-RevisionService)
  
- [v1/role_service.proto](#v1_role_service-proto)
    - [CreateRoleRequest](#bytebase-v1-CreateRoleRequest)
    - [DeleteRoleRequest](#bytebase-v1-DeleteRoleRequest)
    - [GetRoleRequest](#bytebase-v1-GetRoleRequest)
    - [ListRolesRequest](#bytebase-v1-ListRolesRequest)
    - [ListRolesResponse](#bytebase-v1-ListRolesResponse)
    - [Role](#bytebase-v1-Role)
    - [UpdateRoleRequest](#bytebase-v1-UpdateRoleRequest)
  
    - [Role.Type](#bytebase-v1-Role-Type)
  
    - [RoleService](#bytebase-v1-RoleService)
  
- [v1/saved_query_service.proto](#v1_saved_query_service-proto)
    - [CreateSavedQueryRequest](#bytebase-v1-CreateSavedQueryRequest)
    - [DeleteSavedQueryRequest](#bytebase-v1-DeleteSavedQueryRequest)
    - [GetSavedQueryPolicyRequest](#bytebase-v1-GetSavedQueryPolicyRequest)
    - [GetSavedQueryRequest](#bytebase-v1-GetSavedQueryRequest)
    - [ListSavedQueriesRequest](#bytebase-v1-ListSavedQueriesRequest)
    - [ListSavedQueriesResponse](#bytebase-v1-ListSavedQueriesResponse)
    - [MoveMySavedQueriesRequest](#bytebase-v1-MoveMySavedQueriesRequest)
    - [MoveMySavedQueriesResponse](#bytebase-v1-MoveMySavedQueriesResponse)
    - [SavedQuery](#bytebase-v1-SavedQuery)
    - [SavedQueryBinding](#bytebase-v1-SavedQueryBinding)
    - [SavedQueryPolicy](#bytebase-v1-SavedQueryPolicy)
    - [SearchSavedQueriesRequest](#bytebase-v1-SearchSavedQueriesRequest)
    - [SearchSavedQueriesResponse](#bytebase-v1-SearchSavedQueriesResponse)
    - [SearchSavedQueryFoldersRequest](#bytebase-v1-SearchSavedQueryFoldersRequest)
    - [SearchSavedQueryFoldersResponse](#bytebase-v1-SearchSavedQueryFoldersResponse)
    - [SetSavedQueryPolicyRequest](#bytebase-v1-SetSavedQueryPolicyRequest)
    - [UpdateSavedQueryRequest](#bytebase-v1-UpdateSavedQueryRequest)
    - [UpdateSavedQueryStarRequest](#bytebase-v1-UpdateSavedQueryStarRequest)
  
    - [SavedQueryBinding.Level](#bytebase-v1-SavedQueryBinding-Level)
  
    - [SavedQueryService](#bytebase-v1-SavedQueryService)
  
- [v1/service_account_service.proto](#v1_service_account_service-proto)
    - [CreateServiceAccountRequest](#bytebase-v1-CreateServiceAccountRequest)
    - [DeleteServiceAccountRequest](#bytebase-v1-DeleteServiceAccountRequest)
    - [GetServiceAccountRequest](#bytebase-v1-GetServiceAccountRequest)
    - [ListServiceAccountsRequest](#bytebase-v1-ListServiceAccountsRequest)
    - [ListServiceAccountsResponse](#bytebase-v1-ListServiceAccountsResponse)
    - [ServiceAccount](#bytebase-v1-ServiceAccount)
    - [UndeleteServiceAccountRequest](#bytebase-v1-UndeleteServiceAccountRequest)
    - [UpdateServiceAccountRequest](#bytebase-v1-UpdateServiceAccountRequest)
  
    - [ServiceAccountService](#bytebase-v1-ServiceAccountService)
  
- [v1/sheet_service.proto](#v1_sheet_service-proto)
    - [BatchCreateSheetsRequest](#bytebase-v1-BatchCreateSheetsRequest)
    - [BatchCreateSheetsResponse](#bytebase-v1-BatchCreateSheetsResponse)
    - [CreateSheetRequest](#bytebase-v1-CreateSheetRequest)
    - [GetSheetRequest](#bytebase-v1-GetSheetRequest)
    - [Sheet](#bytebase-v1-Sheet)
  
    - [SheetService](#bytebase-v1-SheetService)
  
- [v1/subscription_service.proto](#v1_subscription_service-proto)
    - [CancelPurchaseRequest](#bytebase-v1-CancelPurchaseRequest)
    - [CreatePurchaseRequest](#bytebase-v1-CreatePurchaseRequest)
    - [ExportVCSProviderUsersRequest](#bytebase-v1-ExportVCSProviderUsersRequest)
    - [ExportVCSProviderUsersResponse](#bytebase-v1-ExportVCSProviderUsersResponse)
    - [FeatureGroup](#bytebase-v1-FeatureGroup)
    - [FeatureRequirement](#bytebase-v1-FeatureRequirement)
    - [GetPaymentInfoRequest](#bytebase-v1-GetPaymentInfoRequest)
    - [GetSubscriptionRequest](#bytebase-v1-GetSubscriptionRequest)
    - [ListPurchasePlansRequest](#bytebase-v1-ListPurchasePlansRequest)
    - [ListPurchasePlansResponse](#bytebase-v1-ListPurchasePlansResponse)
    - [PaymentInfo](#bytebase-v1-PaymentInfo)
    - [PlanConfig](#bytebase-v1-PlanConfig)
    - [PlanConfig.FeatureGroupsEntry](#bytebase-v1-PlanConfig-FeatureGroupsEntry)
    - [PlanLimitConfig](#bytebase-v1-PlanLimitConfig)
    - [PlanOffer](#bytebase-v1-PlanOffer)
    - [PurchaseBillingMethod](#bytebase-v1-PurchaseBillingMethod)
    - [PurchaseDiscount](#bytebase-v1-PurchaseDiscount)
    - [PurchasePlan](#bytebase-v1-PurchasePlan)
    - [PurchasePlanAdditional](#bytebase-v1-PurchasePlanAdditional)
    - [PurchaseResponse](#bytebase-v1-PurchaseResponse)
    - [Subscription](#bytebase-v1-Subscription)
    - [SubscriptionEntitlements](#bytebase-v1-SubscriptionEntitlements)
    - [UpdatePurchaseRequest](#bytebase-v1-UpdatePurchaseRequest)
    - [UploadLicenseRequest](#bytebase-v1-UploadLicenseRequest)
    - [VerifyCheckoutSessionRequest](#bytebase-v1-VerifyCheckoutSessionRequest)
    - [VerifyCheckoutSessionResponse](#bytebase-v1-VerifyCheckoutSessionResponse)
  
    - [BillingInterval](#bytebase-v1-BillingInterval)
    - [PaymentInfo.Status](#bytebase-v1-PaymentInfo-Status)
    - [PlanFeature](#bytebase-v1-PlanFeature)
    - [PlanType](#bytebase-v1-PlanType)
    - [PurchaseDiscount.Type](#bytebase-v1-PurchaseDiscount-Type)
    - [PurchasePlanAdditional.Type](#bytebase-v1-PurchasePlanAdditional-Type)
  
    - [SubscriptionService](#bytebase-v1-SubscriptionService)
  
- [v1/workload_identity_service.proto](#v1_workload_identity_service-proto)
    - [CreateWorkloadIdentityRequest](#bytebase-v1-CreateWorkloadIdentityRequest)
    - [DeleteWorkloadIdentityRequest](#bytebase-v1-DeleteWorkloadIdentityRequest)
    - [GetWorkloadIdentityRequest](#bytebase-v1-GetWorkloadIdentityRequest)
    - [ListWorkloadIdentitiesRequest](#bytebase-v1-ListWorkloadIdentitiesRequest)
    - [ListWorkloadIdentitiesResponse](#bytebase-v1-ListWorkloadIdentitiesResponse)
    - [UndeleteWorkloadIdentityRequest](#bytebase-v1-UndeleteWorkloadIdentityRequest)
    - [UpdateWorkloadIdentityRequest](#bytebase-v1-UpdateWorkloadIdentityRequest)
    - [WorkloadIdentity](#bytebase-v1-WorkloadIdentity)
    - [WorkloadIdentityConfig](#bytebase-v1-WorkloadIdentityConfig)
  
    - [WorkloadIdentityConfig.ProviderType](#bytebase-v1-WorkloadIdentityConfig-ProviderType)
  
    - [WorkloadIdentityService](#bytebase-v1-WorkloadIdentityService)
  
- [v1/workspace_service.proto](#v1_workspace_service-proto)
    - [DeleteWorkspaceRequest](#bytebase-v1-DeleteWorkspaceRequest)
    - [GetWorkspaceRequest](#bytebase-v1-GetWorkspaceRequest)
    - [LeaveWorkspaceRequest](#bytebase-v1-LeaveWorkspaceRequest)
    - [ListWorkspacesRequest](#bytebase-v1-ListWorkspacesRequest)
    - [ListWorkspacesResponse](#bytebase-v1-ListWorkspacesResponse)
    - [RotateDirectorySyncTokenRequest](#bytebase-v1-RotateDirectorySyncTokenRequest)
    - [RotateDirectorySyncTokenResponse](#bytebase-v1-RotateDirectorySyncTokenResponse)
    - [UpdateWorkspaceRequest](#bytebase-v1-UpdateWorkspaceRequest)
    - [Workspace](#bytebase-v1-Workspace)
  
    - [WorkspaceService](#bytebase-v1-WorkspaceService)
  
- [Scalar Value Types](#scalar-value-types)



<a name="v1_annotation-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/annotation.proto


 


<a name="bytebase-v1-AuditBehavior"></a>

### AuditBehavior
What an audit payload may carry for a field. One enum rather than a bool per
behavior, because a field has exactly one classification.

| Name | Number | Description |
| ---- | ------ | ----------- |
| AUDIT_BEHAVIOR_UNSPECIFIED | 0 | Recorded as sent. This is a denylist default, so an unannotated secret is written; the inventory lint turns that into a build failure. |
| SENSITIVE | 1 | A credential. It must not reach an audit payload, and the API may return it only on the response that mints it — never on a read path. |
| OMIT | 2 | Must not be recorded, for any reason other than being a credential: unbounded bodies, base64 blobs, bearer capabilities, and personal data. Unlike SENSITIVE it says nothing about the API contract. |



<a name="bytebase-v1-AuthMethod"></a>

### AuthMethod
Authorization method for RPC calls.

| Name | Number | Description |
| ---- | ------ | ----------- |
| AUTH_METHOD_UNSPECIFIED | 0 | Unspecified authorization method. |
| IAM | 1 | Standard IAM authorization check on organizational resources. |
| CUSTOM | 2 | Custom authorization logic. |



<a name="bytebase-v1-CredentialType"></a>

### CredentialType
Type of credential an RPC accepts.

| Name | Number | Description |
| ---- | ------ | ----------- |
| CREDENTIAL_TYPE_UNSPECIFIED | 0 | Any type of credential. |
| END_USER_CREDENTIAL | 1 | The credential of an end user. Service accounts and workload identities are refused. |



<a name="bytebase-v1-MCPDenialReason"></a>

### MCPDenialReason
Why an MCP session may not call an RPC. The mechanism, not the wording: each
value names what its methods actually do, and the serving side turns that
into a sentence. A denial whose stated reason has drifted from the mechanism
is worse than a bare refusal, because it is the thing the next reader trusts
— so a method changing what it does changes its reason here.

One enum covers both refused classes, and every value belongs to exactly one
of them: values 1-6 name a mechanism that breaks the MCP boundary, which is
what FORBIDDEN means, and the others name a scope decision, which is what
EXCLUDED means. CI checks that a reason belongs to the class it is used on.

| Name | Number | Description |
| ---- | ------ | ----------- |
| MCP_DENIAL_REASON_UNSPECIFIED | 0 | No reason recorded. The method is still denied — mcp_method_class is what enforces — and the denial falls back to generic wording. CI rejects this on a method classified FORBIDDEN or EXCLUDED. |
| MINTS_CREDENTIAL | 1 | Puts a token for the caller&#39;s own principal in the response body. |
| RESETS_CREDENTIAL | 2 | Drives the out-of-band reset flow that sets or delivers the secret a login or a credential change accepts. |
| TAKES_OVER_ACCOUNT | 3 | Rewrites an account&#39;s own credentials, which would let the session log in as that account. |
| ENDS_SESSION | 4 | Destroys the human&#39;s own login session, or keeps it from timing out. |
| ENDS_MEMBERSHIP | 5 | Destroys the caller&#39;s own workspace membership and mints a plain workspace token on the way out. |
| MINTS_CREDENTIAL_FOR_OTHERS | 6 | Leaves someone holding a principal the caller is not — by issuing its credential, carrying an existing one out to a host the caller named, choosing what will later be trusted to mint one, or redirecting where one gets delivered.

The others: EXCLUDED. |
| READS_OTHER_USERS_SQL | 10 | Lists saved queries that other people did not share, which no console page does. |
| OPENS_AN_ADMIN_CONNECTION | 11 | Runs any SQL on the instance&#39;s admin connection, without checking the statement or masking the result. |
| SENDS_DATA_TO_A_THIRD_PARTY | 12 | Spends a stored workspace credential on an outbound call to a third party, which puts whatever the caller passes outside the product. |
| MANAGES_BILLING | 15 | Buys, changes or reads the workspace&#39;s subscription and payment details. |



<a name="bytebase-v1-MCPMethodClass"></a>

### MCPMethodClass
Classification of an RPC for MCP (AI agent) sessions. The effective
authorization of an MCP session is this classification intersected with the
caller&#39;s own RBAC: it can only ever narrow what the human could do, never
widen it.
Every value is enforced, at the gate on the internal MCP chain. READ and
WRITE are the serving classes the workspace&#39;s MCP capability ceiling selects
between, EXCLUDED and FORBIDDEN are served by no ceiling, and an unclassified
method is refused rather than served. Annotating a method is therefore a
change to what an MCP session can reach, taking effect on the next request.
READ and WRITE methods are also disclosed to workspace admins, as capability
rows on the Access policy page, so annotating a method changes what the
product promises as well as what it serves.

| Name | Number | Description |
| ---- | ------ | ----------- |
| MCP_METHOD_CLASS_UNSPECIFIED | 0 | Not yet classified, and refused. CI rejects this value on any v1 RPC, so it survives only inside a build that has not been linted: a new RPC is classified before it can ship, and one that somehow reaches an MCP session unclassified is denied rather than guessed at. |
| READ | 1 | Served to a read-only MCP session and above. |
| WRITE | 2 | Served to a read-write MCP session only. This is a serving mode, not a verb: a method that only reads still belongs here when a read-only session has no business calling it — taking a copy of data out of the product, or generating migration DDL from a schema the caller supplied. |
| FORBIDDEN | 3 | Never reachable by an MCP session, whatever the caller&#39;s own permissions are. These methods escape the MCP boundary rather than merely exercising a permission: a human with the permission uses the console; an agent acting for them does not get to. |
| EXCLUDED | 4 | Served by no MCP capability ceiling, which is a product decision and not a durable never: billing, a chat with the AI service, an admin connection to a database, and lists of other people&#39;s SQL. |


 


<a name="v1_annotation-proto-extensions"></a>

### File-level Extensions
| Extension | Type | Base | Number | Description |
| --------- | ---- | ---- | ------ | ----------- |
| audit_behavior | AuditBehavior | .google.protobuf.FieldOptions | 100010 | How the audit log treats this field. |
| allow_without_credential | bool | .google.protobuf.MethodOptions | 100000 | Whether the method allows access without authentication credentials. |
| audit | bool | .google.protobuf.MethodOptions | 100003 | Whether to audit calls to this method. |
| auth_method | AuthMethod | .google.protobuf.MethodOptions | 100002 | The authorization method to use for this RPC. |
| credential_type | CredentialType | .google.protobuf.MethodOptions | 100007 | Which type of credential the method accepts. |
| mcp_denial_reason | MCPDenialReason | .google.protobuf.MethodOptions | 100005 | Why an MCP session may not call the method. Meaningful only alongside mcp_method_class = FORBIDDEN or EXCLUDED, and required on both: the denial names it so the agent, and the operator reading the audit row, learn why rather than just that it was refused, and an exclusion whose reason nobody wrote down is one nobody can revisit.

100006 was mcp_exclusion_reason, folded into mcp_denial_reason above. Do not reuse the number: an extend block cannot carry a `reserved` statement, so this comment is the only marker, and a binary built before the merge reads 100006 as the old enum — giving that number a new meaning would let it read a confident wrong answer instead of nothing. |
| mcp_method_class | MCPMethodClass | .google.protobuf.MethodOptions | 100004 | How the method is classified for MCP (AI agent) sessions. |
| permission | string | .google.protobuf.MethodOptions | 100001 | The permission required to call this method. |

 

 



<a name="v1_access_grant_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/access_grant_service.proto



<a name="bytebase-v1-AccessGrant"></a>

### AccessGrant



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the access grant, generated by the server. Format: projects/{project}/accessGrants/{access_grant} The {access_grant} segment is a server-generated unique ID. |
| creator | [string](#string) |  | The creator of the access grant, the caller who requested it. Format: users/{email} |
| status | [AccessGrant.Status](#bytebase-v1-AccessGrant-Status) |  | The status of the access grant. An ACTIVE grant with `expire_time` in the past is effectively expired and no longer authorizes access. Use `expire_time` to determine whether an ACTIVE grant has expired. |
| expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The expiration time of the access grant. |
| ttl | [google.protobuf.Duration](#google-protobuf-Duration) |  | Input only. The time-to-live duration for the access grant. The server computes `expire_time` from this value at activation time. |
| issue | [string](#string) |  | The issue associated with the access grant. Can be empty. Format: projects/{project}/issues/{issue} |
| targets | [string](#string) | repeated | The target databases for this access grant. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| query | [string](#string) |  | The query permission granted. |
| unmask | [bool](#bool) |  | Whether the grant allows unmasking sensitive data. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| reason | [string](#string) |  |  |
| export | [bool](#bool) |  | Whether the grant allows exporting the query result. An active grant with export=true grants bb.sql.export for this query until the grant expires. |
| schema | [string](#string) |  | The default schema to execute the query. |
| container | [string](#string) |  | The container name to execute the query against, used for CosmosDB only. |






<a name="bytebase-v1-ActivateAccessGrantRequest"></a>

### ActivateAccessGrantRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the access grant to activate. Format: projects/{project}/accessGrants/{access_grant} |






<a name="bytebase-v1-CreateAccessGrantRequest"></a>

### CreateAccessGrantRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent project for the access grant. Format: projects/{project} |
| access_grant | [AccessGrant](#bytebase-v1-AccessGrant) |  | The access grant to create. |






<a name="bytebase-v1-GetAccessGrantRequest"></a>

### GetAccessGrantRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the access grant to retrieve. Format: projects/{project}/accessGrants/{access_grant} |






<a name="bytebase-v1-ListAccessGrantsRequest"></a>

### ListAccessGrantsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent project of the access grants. Format: projects/{project} |
| page_size | [int32](#int32) |  | The maximum number of access grants to return. |
| page_token | [string](#string) |  | A page token from a previous ListAccessGrants call. |
| filter | [string](#string) |  | Filter expression using AIP-160 syntax. Supported fields: - name: the fullname in &#34;projects/{project}/accessGrants/{access_grant}&#34; format, support &#34;==&#34; operator. - creator: the creator name in &#34;users/{email}&#34; format, support &#34;==&#34; operator. - status: the access status, support &#34;==&#34; and &#34;in&#34; operator. - issue: the access issue fullname, support &#34;==&#34; operator. - expire_time: the access expire time in &#34;2006-01-02T15:04:05Z07:00&#34; format, support &#34;&gt;=&#34;, &#34;&gt;&#34;, &#34;&lt;=&#34; and &#34;&lt;&#34; operator. - create_time: the access creation time in &#34;2006-01-02T15:04:05Z07:00&#34; format, support &#34;&gt;=&#34;, &#34;&gt;&#34;, &#34;&lt;=&#34; and &#34;&lt;&#34; operator. - query: the access query, support &#34;==&#34; and &#34;.contains(xx)&#34; operator. Equality trims only boundary ASCII space, tab, LF, CR, vertical tab, and form feed. - query_hash: supports &#34;==&#34; with a lowercase hexadecimal SHA-256 digest of the UTF-8 query after the same boundary trim. Internal whitespace and Unicode remain unchanged. - schema: execution schema, supports &#34;==&#34;; empty matches only empty or absent values. - container: execution container, supports &#34;==&#34;; empty matches only empty or absent values. - target: the target database fullname, support &#34;==&#34; operator. - unmask: whether the grant allows unmasking sensitive data, support &#34;==&#34; operator with a boolean literal. - export: whether the grant allows exporting the query result, support &#34;==&#34; operator with a boolean literal.

Examples: - creator == &#34;users/dev@example.com&#34; - status == &#34;ACTIVE&#34; - status in [&#34;ACTIVE&#34;, &#34;PENDING&#34;] - creator == &#34;users/dev@example.com&#34; &amp;&amp; status == &#34;ACTIVE&#34; - issue == &#34;projects/x/issues/123&#34; - status == &#34;ACTIVE&#34; &amp;&amp; expire_time &gt; &#34;2024-02-01T00:00:00Z&#34; - target == &#34;instances/sample/databases/employee&#34; - unmask == true - export == true &amp;&amp; status == &#34;ACTIVE&#34; |
| order_by | [string](#string) |  | The order by of access grants. Support creator, expire_time, create_time. The default sorting order is ascending. For example: - order_by = &#34;creator&#34; - order_by = &#34;expire_time desc&#34; - order_by = &#34;expire_time asc, create_time desc&#34; |






<a name="bytebase-v1-ListAccessGrantsResponse"></a>

### ListAccessGrantsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| access_grants | [AccessGrant](#bytebase-v1-AccessGrant) | repeated | The access grants from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-RevokeAccessGrantRequest"></a>

### RevokeAccessGrantRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the access grant to revoke. Format: projects/{project}/accessGrants/{access_grant} |






<a name="bytebase-v1-SearchMyAccessGrantsRequest"></a>

### SearchMyAccessGrantsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent project to search in. Format: projects/{project} |
| page_size | [int32](#int32) |  | The maximum number of access grants to return. |
| page_token | [string](#string) |  | A page token from a previous SearchMyAccessGrants call. |
| filter | [string](#string) |  | Check the filter field in the ListAccessGrantsRequest message. |
| order_by | [string](#string) |  | Check the order_by field in the ListAccessGrantsRequest message. |






<a name="bytebase-v1-SearchMyAccessGrantsResponse"></a>

### SearchMyAccessGrantsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| access_grants | [AccessGrant](#bytebase-v1-AccessGrant) | repeated | The access grants from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |





 


<a name="bytebase-v1-AccessGrant-Status"></a>

### AccessGrant.Status
The status of the access grant.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 |  |
| PENDING | 1 | The access grant is pending approval. |
| ACTIVE | 2 | The access grant is active. Check `expire_time` to determine whether the grant is still valid or has expired. |
| REVOKED | 3 | The access grant has been revoked. |


 

 


<a name="bytebase-v1-AccessGrantService"></a>

### AccessGrantService
AccessGrantService manages temporary access grants within projects.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetAccessGrant | [GetAccessGrantRequest](#bytebase-v1-GetAccessGrantRequest) | [AccessGrant](#bytebase-v1-AccessGrant) | Gets an access grant by name. |
| ListAccessGrants | [ListAccessGrantsRequest](#bytebase-v1-ListAccessGrantsRequest) | [ListAccessGrantsResponse](#bytebase-v1-ListAccessGrantsResponse) | Lists access grants in a project. |
| CreateAccessGrant | [CreateAccessGrantRequest](#bytebase-v1-CreateAccessGrantRequest) | [AccessGrant](#bytebase-v1-AccessGrant) | Creates an access grant. |
| ActivateAccessGrant | [ActivateAccessGrantRequest](#bytebase-v1-ActivateAccessGrantRequest) | [AccessGrant](#bytebase-v1-AccessGrant) | Activates a revoked access grant again. Its request must have been approved, and it must not have expired. An active grant is returned unchanged. |
| RevokeAccessGrant | [RevokeAccessGrantRequest](#bytebase-v1-RevokeAccessGrantRequest) | [AccessGrant](#bytebase-v1-AccessGrant) | Revokes an active access grant. |
| SearchMyAccessGrants | [SearchMyAccessGrantsRequest](#bytebase-v1-SearchMyAccessGrantsRequest) | [SearchMyAccessGrantsResponse](#bytebase-v1-SearchMyAccessGrantsResponse) | Searches access grants created by the caller. |

 



<a name="v1_common-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/common.proto



<a name="bytebase-v1-PermissionDeniedDetail"></a>

### PermissionDeniedDetail
PermissionDeniedDetail provides structured information about permission failures.
Used as error detail when returning CodePermissionDenied errors.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| method | [string](#string) |  | The API method that was called. |
| required_permissions | [string](#string) | repeated | The permissions required but not granted to the user. |
| resources | [string](#string) | repeated | The resources the user was trying to access. |






<a name="bytebase-v1-Position"></a>

### Position
Position in a text expressed as one-based line and one-based column.
We use 1-based numbering to match the majority of industry standards:
- Monaco Editor uses 1-based (https://microsoft.github.io/monaco-editor/typedoc/interfaces/IPosition.html)
- GitHub Actions uses 1-based (https://docs.github.com/en/actions/using-workflows/workflow-commands-for-github-actions#setting-an-error-message)
- Most text editors display 1-based positions to users
Note: LSP uses 0-based (https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/#position),
but we follow the canonical user-facing standards.

Handling unknown positions:
- If the entire position is unknown, leave this field as nil/undefined
- If only line is known, set line and leave column as 0 (e.g., line=5, column=0)
- If only column is known (rare), set column and leave line as 0
Frontends should check for nil/undefined/zero values and handle them appropriately.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| line | [int32](#int32) |  | Line position in a text (one-based). First line of the text is line 1. A value of 0 indicates the line information is unknown. |
| column | [int32](#int32) |  | Column position in a text (one-based). Column is measured in Unicode code points (characters/runes), not bytes or grapheme clusters. First character of the line is column 1. A value of 0 indicates the column information is unknown.

Examples: - &#34;SELECT * FROM t&#34; - column 8 is &#39;*&#39; - &#34;SELECT 你好 FROM t&#34; - column 8 is &#39;你&#39; (even though it&#39;s at byte offset 7) - &#34;SELECT 😀 FROM t&#34; - column 8 is &#39;😀&#39; (even though it&#39;s 4 bytes in UTF-8) |






<a name="bytebase-v1-Range"></a>

### Range
Range represents a span within a text or sequence.
Whether the indices are byte offsets or character indices depends on the context.
Check the documentation of the field using Range for specific semantics.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start | [int32](#int32) |  | Start index (inclusive). |
| end | [int32](#int32) |  | End index (exclusive). |





 


<a name="bytebase-v1-ApprovalStatus"></a>

### ApprovalStatus
Approval workflow status for an issue or a plan.
Lives at the top level so both plan_service.proto and issue_service.proto
can reference it without a circular import.

| Name | Number | Description |
| ---- | ------ | ----------- |
| APPROVAL_STATUS_UNSPECIFIED | 0 | No approval workflow has started, including for a linked draft issue. |
| CHECKING | 1 | Approval checks are being evaluated. |
| PENDING | 2 | Approval is pending. |
| APPROVED | 3 | Issue has been approved. |
| REJECTED | 4 | Issue has been rejected. |
| SKIPPED | 5 | Approval was skipped. |



<a name="bytebase-v1-Engine"></a>

### Engine
Database engine type.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ENGINE_UNSPECIFIED | 0 | Unspecified database engine. |
| CLICKHOUSE | 1 | ClickHouse columnar database. |
| MYSQL | 2 | MySQL relational database. |
| POSTGRES | 3 | PostgreSQL relational database. |
| SNOWFLAKE | 4 | Snowflake cloud data warehouse. |
| TIDB | 6 | TiDB distributed SQL database. |
| MONGODB | 7 | MongoDB document database. |
| REDIS | 8 | Redis key-value store. |
| ORACLE | 9 | Oracle relational database. |
| SPANNER | 10 | Google Cloud Spanner distributed database. |
| MSSQL | 11 | Microsoft SQL Server relational database. |
| REDSHIFT | 12 | Amazon Redshift data warehouse. |
| MARIADB | 13 | MariaDB relational database. |
| OCEANBASE | 14 | OceanBase distributed database. |
| STARROCKS | 15 | StarRocks analytics database. |
| DORIS | 16 | Apache Doris analytics database. |
| HIVE | 17 | Apache Hive data warehouse. |
| ELASTICSEARCH | 18 | Elasticsearch search engine. |
| BIGQUERY | 19 | Google BigQuery data warehouse. |
| DYNAMODB | 20 | Amazon DynamoDB NoSQL database. |
| DATABRICKS | 21 | Databricks lakehouse platform. |
| COCKROACHDB | 22 | CockroachDB distributed SQL database. |
| COSMOSDB | 23 | Azure Cosmos DB multi-model database. |
| TRINO | 24 | Trino distributed SQL query engine. |
| CASSANDRA | 25 | Apache Cassandra NoSQL database. |



<a name="bytebase-v1-ExportDestination"></a>

### ExportDestination
Where an export goes. Values are added as destinations are supported.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXPORT_DESTINATION_UNSPECIFIED | 0 | Treated as DOWNLOAD. |
| DOWNLOAD | 1 | Return the export in the response. |
| SHAREPOINT | 2 | Upload the export to the project&#39;s SharePoint export destination. |



<a name="bytebase-v1-ExportFormat"></a>

### ExportFormat
Data export format.

| Name | Number | Description |
| ---- | ------ | ----------- |
| FORMAT_UNSPECIFIED | 0 | Unspecified export format. |
| CSV | 1 | Comma-separated values format. |
| JSON | 2 | JavaScript Object Notation format. |
| SQL | 3 | SQL statements format. |
| XLSX | 4 | Microsoft Excel spreadsheet format. |



<a name="bytebase-v1-IssueStatus"></a>

### IssueStatus
The status of an issue.
Lives at the top level so both plan_service.proto and issue_service.proto
can reference it without a circular import.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ISSUE_STATUS_UNSPECIFIED | 0 | Unspecified status. |
| OPEN | 1 | Issue is open and active. |
| DONE | 2 | Issue is completed. |
| CANCELED | 3 | Issue is canceled. |



<a name="bytebase-v1-RiskLevel"></a>

### RiskLevel
RiskLevel is the risk level.

| Name | Number | Description |
| ---- | ------ | ----------- |
| RISK_LEVEL_UNSPECIFIED | 0 | Unspecified risk level. |
| LOW | 1 | Low risk operation. |
| MODERATE | 2 | Moderate risk operation. |
| HIGH | 3 | High risk operation. |



<a name="bytebase-v1-State"></a>

### State
Resource lifecycle state.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATE_UNSPECIFIED | 0 |  |
| ACTIVE | 1 | Resource is active and operational. |
| DELETED | 2 | Resource is soft-deleted but may be recoverable. |



<a name="bytebase-v1-StatementType"></a>

### StatementType
StatementType represents the type of SQL statement.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATEMENT_TYPE_UNSPECIFIED | 0 |  |
| CREATE_DATABASE | 1 | DDL - CREATE statements |
| CREATE_TABLE | 2 |  |
| CREATE_VIEW | 3 |  |
| CREATE_INDEX | 4 |  |
| CREATE_SEQUENCE | 5 |  |
| CREATE_SCHEMA | 6 |  |
| CREATE_FUNCTION | 7 |  |
| CREATE_TRIGGER | 8 |  |
| CREATE_PROCEDURE | 9 |  |
| CREATE_EVENT | 10 |  |
| CREATE_EXTENSION | 11 |  |
| CREATE_TYPE | 12 |  |
| DROP_DATABASE | 20 | DDL - DROP statements |
| DROP_TABLE | 21 |  |
| DROP_VIEW | 22 |  |
| DROP_INDEX | 23 |  |
| DROP_SEQUENCE | 24 |  |
| DROP_SCHEMA | 25 |  |
| DROP_FUNCTION | 26 |  |
| DROP_TRIGGER | 27 |  |
| DROP_PROCEDURE | 28 |  |
| DROP_EVENT | 29 |  |
| DROP_EXTENSION | 30 |  |
| DROP_TYPE | 31 |  |
| ALTER_DATABASE | 40 | DDL - ALTER statements |
| ALTER_TABLE | 41 |  |
| ALTER_VIEW | 42 |  |
| ALTER_SEQUENCE | 43 |  |
| ALTER_EVENT | 44 |  |
| ALTER_TYPE | 45 |  |
| ALTER_INDEX | 46 |  |
| TRUNCATE | 50 | DDL - Other |
| RENAME | 51 |  |
| RENAME_INDEX | 52 |  |
| RENAME_SCHEMA | 53 |  |
| RENAME_SEQUENCE | 54 |  |
| COMMENT | 55 |  |
| INSERT | 60 | DML statements |
| UPDATE | 61 |  |
| DELETE | 62 |  |
| MERGE | 63 |  |
| EXECUTE | 70 | A statement that runs procedural or dynamic code: a procedure call (CALL, T-SQL EXEC), a prepared or dynamic statement (EXECUTE, EXECUTE IMMEDIATE, EXEC of a SQL string), or an anonymous block (PostgreSQL DO, Oracle BEGIN ... END). |



<a name="bytebase-v1-VCSType"></a>

### VCSType
Version control system type.

| Name | Number | Description |
| ---- | ------ | ----------- |
| VCS_TYPE_UNSPECIFIED | 0 | Unspecified VCS type. |
| GITHUB | 1 | GitHub version control platform. |
| GITLAB | 2 | GitLab version control platform. |
| BITBUCKET | 3 | Bitbucket version control platform. |
| AZURE_DEVOPS | 4 | Azure DevOps version control platform. |



<a name="bytebase-v1-WebhookType"></a>

### WebhookType
Webhook integration type.

| Name | Number | Description |
| ---- | ------ | ----------- |
| WEBHOOK_TYPE_UNSPECIFIED | 0 | Unspecified type. |
| SLACK | 1 | Slack integration. |
| DISCORD | 2 | Discord integration. |
| TEAMS | 3 | Microsoft Teams integration. |
| DINGTALK | 4 | DingTalk integration. |
| FEISHU | 5 | Feishu integration. |
| WECOM | 6 | WeCom (WeChat Work) integration. |
| LARK | 7 | Lark integration. |
| GOOGLE_CHAT | 8 | Google Chat integration. |


 

 

 



<a name="v1_rollout_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/rollout_service.proto



<a name="bytebase-v1-BatchCancelTaskRunsRequest"></a>

### BatchCancelTaskRunsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The task name for the taskRuns. Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task} Use `projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/-` to cancel task runs under the same stage. |
| task_runs | [string](#string) | repeated | The taskRuns to cancel. Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |






<a name="bytebase-v1-BatchCancelTaskRunsResponse"></a>

### BatchCancelTaskRunsResponse







<a name="bytebase-v1-BatchRunTasksRequest"></a>

### BatchRunTasksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The stage name for the tasks. Format: projects/{project}/plans/{plan}/rollout/stages/{stage} |
| tasks | [string](#string) | repeated | The tasks to run. Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task} |
| run_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) | optional | The task run should run after run_time. |
| skip_prior_backup | [bool](#bool) |  | If true, skip prior backup for this run even if the task has prior backup enabled. |






<a name="bytebase-v1-BatchRunTasksResponse"></a>

### BatchRunTasksResponse







<a name="bytebase-v1-BatchSkipTasksRequest"></a>

### BatchSkipTasksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The stage name for the tasks. Format: projects/{project}/plans/{plan}/rollout/stages/{stage} |
| tasks | [string](#string) | repeated | The tasks to skip. Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task} |
| reason | [string](#string) |  | The reason for skipping the tasks. |






<a name="bytebase-v1-BatchSkipTasksResponse"></a>

### BatchSkipTasksResponse







<a name="bytebase-v1-CreateRolloutRequest"></a>

### CreateRolloutRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent plan for which this rollout will be created. Format: projects/{project}/plans/{plan} |
| target | [string](#string) | optional | Create the rollout only for the specified target. Format: environments/{environment} If unspecified, all stages are created. If set to &#34;&#34;, no stages are created. |






<a name="bytebase-v1-GetRolloutRequest"></a>

### GetRolloutRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the rollout to retrieve. This is the rollout resource name, which is the plan name plus /rollout suffix. Format: projects/{project}/plans/{plan}/rollout |






<a name="bytebase-v1-GetTaskRunLogRequest"></a>

### GetTaskRunLogRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |






<a name="bytebase-v1-GetTaskRunRequest"></a>

### GetTaskRunRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |






<a name="bytebase-v1-GetTaskRunSessionRequest"></a>

### GetTaskRunSessionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |






<a name="bytebase-v1-ListRolloutsRequest"></a>

### ListRolloutsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of rollouts. Format: projects/{project} Use &#34;projects/-&#34; to list all rollouts from all projects. |
| page_size | [int32](#int32) |  | The maximum number of rollouts to return. The service may return fewer than this value. If unspecified, at most 10 rollouts will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListRollouts` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListRollouts` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter rollouts returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - update_time: rollout update time in &#34;2006-01-02T15:04:05Z07:00&#34; format, support &#34;&gt;=&#34; or &#34;&lt;=&#34; operator. - task_type: the task type, support &#34;in&#34; operator, check the Task.Type enum for the values.

For example: update_time &gt;= &#34;2025-01-02T15:04:05Z07:00&#34; task_type in [&#34;DATABASE_MIGRATE&#34;, &#34;DATABASE_CREATE&#34;] |






<a name="bytebase-v1-ListRolloutsResponse"></a>

### ListRolloutsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rollouts | [Rollout](#bytebase-v1-Rollout) | repeated | The rollouts from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-ListTaskRunsRequest"></a>

### ListTaskRunsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of taskRuns. Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task} Use &#34;projects/{project}/plans/{plan}/rollout/stages/-/tasks/-&#34; to list all taskRuns from a rollout. |
| page_size | [int32](#int32) |  | The maximum number of task runs to return. The service may return fewer than this value. If unspecified, at most 1000 task runs will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListTaskRuns` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListTaskRuns` must match the call that provided the page token. |






<a name="bytebase-v1-ListTaskRunsResponse"></a>

### ListTaskRunsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| task_runs | [TaskRun](#bytebase-v1-TaskRun) | repeated | The taskRuns from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-PreviewTaskRunRollbackRequest"></a>

### PreviewTaskRunRollbackRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |






<a name="bytebase-v1-PreviewTaskRunRollbackResponse"></a>

### PreviewTaskRunRollbackResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| statement | [string](#string) |  | The rollback SQL statement that would undo the task run. |






<a name="bytebase-v1-Rollout"></a>

### Rollout



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the rollout. Format: projects/{project}/plans/{plan}/rollout |
| title | [string](#string) |  | The title of the rollout, inherited from the associated plan. This field is output only and cannot be directly set. |
| stages | [Stage](#bytebase-v1-Stage) | repeated | Stages and thus tasks of the rollout. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="bytebase-v1-Stage"></a>

### Stage



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage} Use &#34;-&#34; for {stage} when the stage has no environment or deleted environment. |
| id | [string](#string) |  | id is the environment id of the stage. e.g., &#34;prod&#34;. Use &#34;-&#34; when the stage has no environment or deleted environment. |
| environment | [string](#string) |  | environment is the environment of the stage. Format: environments/{environment} for valid environments, or &#34;environments/-&#34; for stages without environment or with deleted environments. |
| tasks | [Task](#bytebase-v1-Task) | repeated | The tasks within this stage. |






<a name="bytebase-v1-Task"></a>

### Task



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task} |
| spec_id | [string](#string) |  | A UUID4 string that uniquely identifies the Spec. |
| status | [Task.Status](#bytebase-v1-Task-Status) |  | Status is the status of the task. |
| skipped_reason | [string](#string) |  | The reason why the task was skipped. |
| type | [Task.Type](#bytebase-v1-Task-Type) |  |  |
| target | [string](#string) |  | Format: instances/{instance} or projects/{project}/instances/{instance} if the task is DatabaseCreate. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| database_create | [Task.DatabaseCreate](#bytebase-v1-Task-DatabaseCreate) |  |  |
| database_update | [Task.DatabaseUpdate](#bytebase-v1-Task-DatabaseUpdate) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) | optional | The update_time is the update time of latest task run. If there are no task runs, it will be empty. |
| run_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) | optional | The run_time is the scheduled run time of latest task run. If there are no task runs or the task run is not scheduled, it will be empty. |
| skipper | [string](#string) |  | The user who skipped the task. Format: users/hello@world.com |
| skip_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the task was skipped. |






<a name="bytebase-v1-Task-DatabaseCreate"></a>

### Task.DatabaseCreate
Payload for creating a new database.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sheet | [string](#string) |  | Format: projects/{project}/sheets/{sheet} |






<a name="bytebase-v1-Task-DatabaseUpdate"></a>

### Task.DatabaseUpdate
Payload for updating a database schema.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sheet | [string](#string) |  | Format: projects/{project}/sheets/{sheet} |
| release | [string](#string) |  | Format: projects/{project}/releases/{release} |
| release_state | [Task.ReleaseState](#bytebase-v1-Task-ReleaseState) |  | The release&#39;s file state on the target database when the rollout was created. Set only for a versioned release. The run reads the database&#39;s revisions again when it starts. |






<a name="bytebase-v1-Task-ReleaseState"></a>

### Task.ReleaseState



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| pending_ranges | [Task.ReleaseState.Range](#bytebase-v1-Task-ReleaseState-Range) | repeated | The release&#39;s files the task will apply, as half-open ranges of positions in the release&#39;s `files`, ascending. Every other file&#39;s version had a live revision on the database. |
| pending_count | [int32](#int32) |  | The number of files the task will apply: the ranges&#39; total length. |
| applied_count | [int32](#int32) |  | The number of the release&#39;s versions already applied. |
| compute_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the state was computed. |
| deleted_revisions | [Task.ReleaseState.DeletedRevision](#bytebase-v1-Task-ReleaseState-DeletedRevision) | repeated | The versions to apply that had a deleted revision, in release order. |






<a name="bytebase-v1-Task-ReleaseState-DeletedRevision"></a>

### Task.ReleaseState.DeletedRevision



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| version | [string](#string) |  |  |
| delete_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the newest revision of this version was deleted. |
| deleter | [string](#string) |  | The user who deleted it. Format: users/hello@world.com |






<a name="bytebase-v1-Task-ReleaseState-Range"></a>

### Task.ReleaseState.Range



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start | [int32](#int32) |  |  |
| end | [int32](#int32) |  |  |






<a name="bytebase-v1-TaskRun"></a>

### TaskRun



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |
| creator | [string](#string) |  | Format: users/hello@world.com |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| status | [TaskRun.Status](#bytebase-v1-TaskRun-Status) |  | The current execution status of the task run. |
| detail | [string](#string) |  | Below are the results of a task run. Detailed information about the task run result. |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The time when the task run started execution. |
| has_prior_backup | [bool](#bool) |  | Indicates whether a prior backup was created for this task run. When true, rollback SQL can be generated via PreviewTaskRunRollback. Backup details are available in the task run logs. |
| scheduler_info | [TaskRun.SchedulerInfo](#bytebase-v1-TaskRun-SchedulerInfo) |  | Scheduling information about the task run. |
| run_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) | optional | The task run should run after run_time. This can only be set when creating the task run calling BatchRunTasks. |






<a name="bytebase-v1-TaskRun-SchedulerInfo"></a>

### TaskRun.SchedulerInfo
Information about task run scheduling.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The time when the scheduling info was reported. |
| waiting_cause | [TaskRun.SchedulerInfo.WaitingCause](#bytebase-v1-TaskRun-SchedulerInfo-WaitingCause) |  | The cause for the task run waiting. |






<a name="bytebase-v1-TaskRun-SchedulerInfo-WaitingCause"></a>

### TaskRun.SchedulerInfo.WaitingCause
Information about why a task run is waiting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parallel_tasks_limit | [bool](#bool) |  | Waiting due to parallel tasks limit. |






<a name="bytebase-v1-TaskRunLog"></a>

### TaskRunLog



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun}/log |
| entries | [TaskRunLogEntry](#bytebase-v1-TaskRunLogEntry) | repeated | The log entries for this task run. |
| commands_purged | [bool](#bool) |  | Whether the executed statements were deleted from this log under the workspace&#39;s log retention policy. The entries left do not tell what ran. |






<a name="bytebase-v1-TaskRunLogEntry"></a>

### TaskRunLogEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [TaskRunLogEntry.Type](#bytebase-v1-TaskRunLogEntry-Type) |  | The type of this log entry. |
| log_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The time when the log was recorded. |
| replica_id | [string](#string) |  | The replica ID for this log entry. |
| schema_dump | [TaskRunLogEntry.SchemaDump](#bytebase-v1-TaskRunLogEntry-SchemaDump) |  | Schema dump details (if type is SCHEMA_DUMP). |
| command_execute | [TaskRunLogEntry.CommandExecute](#bytebase-v1-TaskRunLogEntry-CommandExecute) |  | Command execution details (if type is COMMAND_EXECUTE). |
| database_sync | [TaskRunLogEntry.DatabaseSync](#bytebase-v1-TaskRunLogEntry-DatabaseSync) |  | Database sync details (if type is DATABASE_SYNC). |
| transaction_control | [TaskRunLogEntry.TransactionControl](#bytebase-v1-TaskRunLogEntry-TransactionControl) |  | Transaction control details (if type is TRANSACTION_CONTROL). |
| prior_backup | [TaskRunLogEntry.PriorBackup](#bytebase-v1-TaskRunLogEntry-PriorBackup) |  | Prior backup details (if type is PRIOR_BACKUP). |
| retry_info | [TaskRunLogEntry.RetryInfo](#bytebase-v1-TaskRunLogEntry-RetryInfo) |  | Retry information details (if type is RETRY_INFO). |
| compute_diff | [TaskRunLogEntry.ComputeDiff](#bytebase-v1-TaskRunLogEntry-ComputeDiff) |  | Compute diff details (if type is COMPUTE_DIFF). |
| release_file_execute | [TaskRunLogEntry.ReleaseFileExecute](#bytebase-v1-TaskRunLogEntry-ReleaseFileExecute) |  | Release file execution details (if type is RELEASE_FILE_EXECUTE). |
| ghost_migration | [TaskRunLogEntry.GhostMigration](#bytebase-v1-TaskRunLogEntry-GhostMigration) |  | gh-ost migration details (if type is GHOST_MIGRATION). |






<a name="bytebase-v1-TaskRunLogEntry-CommandExecute"></a>

### TaskRunLogEntry.CommandExecute
Command execution details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| log_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the command was logged. |
| range | [Range](#bytebase-v1-Range) |  | The byte offset range of the executed command in the sheet. Uses byte offsets (not character indices) for efficient slicing of sheet content bytes. Example: For &#34;SELECT 你好;&#34; in a UTF-8 sheet, range [0, 13) represents all 13 bytes. |
| statement | [string](#string) |  | The full text of the executed statement, with no length limit. Set instead of `range` when Bytebase generated the SQL, as for a declarative release, because no sheet contains it. Empty otherwise. |
| grouped_statements | [int32](#int32) |  | The number of statements in the range, when several fast ones were logged as one group. Unset otherwise. |
| response | [TaskRunLogEntry.CommandExecute.CommandResponse](#bytebase-v1-TaskRunLogEntry-CommandExecute-CommandResponse) |  | The response from executing the command. |






<a name="bytebase-v1-TaskRunLogEntry-CommandExecute-CommandResponse"></a>

### TaskRunLogEntry.CommandExecute.CommandResponse
Command execution response.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| log_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the response was logged. |
| error | [string](#string) |  | Error message if command execution failed. |
| affected_rows | [int64](#int64) |  | Total affected rows. |
| all_affected_rows | [int64](#int64) | repeated | `all_affected_rows` is the affected rows of each command. `all_affected_rows` may be unavailable if the database driver doesn&#39;t support it. Caller should fallback to `affected_rows` in that case. |






<a name="bytebase-v1-TaskRunLogEntry-ComputeDiff"></a>

### TaskRunLogEntry.ComputeDiff
Schema diff computation details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When diff computation started. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When diff computation ended. |
| error | [string](#string) |  | Error message if computation failed. |






<a name="bytebase-v1-TaskRunLogEntry-DatabaseSync"></a>

### TaskRunLogEntry.DatabaseSync
Database synchronization details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the database sync started. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the database sync ended. |
| error | [string](#string) |  | Error message if sync failed. |






<a name="bytebase-v1-TaskRunLogEntry-GhostMigration"></a>

### TaskRunLogEntry.GhostMigration
gh-ost migration details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the gh-ost migration started. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the gh-ost migration ended. |
| error | [string](#string) |  | Error message if the gh-ost migration failed. |






<a name="bytebase-v1-TaskRunLogEntry-PriorBackup"></a>

### TaskRunLogEntry.PriorBackup
Prior backup operation details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the backup started. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the backup ended. |
| prior_backup_detail | [TaskRunLogEntry.PriorBackup.PriorBackupDetail](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail) |  | The backup details. |
| error | [string](#string) |  | Error message if the backup failed. |






<a name="bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail"></a>

### TaskRunLogEntry.PriorBackup.PriorBackupDetail
Prior backup detail for rollback purposes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| items | [TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item) | repeated | The list of backed up tables. |






<a name="bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item"></a>

### TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item
A single backup table mapping.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| source_table | [TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item.Table](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item-Table) |  | The original table information. |
| target_table | [TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item.Table](#bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item-Table) |  | The target backup table information. |
| start_position | [Position](#bytebase-v1-Position) |  | The start position in the SQL statement. |
| end_position | [Position](#bytebase-v1-Position) |  | The end position in the SQL statement. |






<a name="bytebase-v1-TaskRunLogEntry-PriorBackup-PriorBackupDetail-Item-Table"></a>

### TaskRunLogEntry.PriorBackup.PriorBackupDetail.Item.Table
Table information.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| database | [string](#string) |  | The database information. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| schema | [string](#string) |  | The schema name. |
| table | [string](#string) |  | The table name. |






<a name="bytebase-v1-TaskRunLogEntry-ReleaseFileExecute"></a>

### TaskRunLogEntry.ReleaseFileExecute
Release file execution details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| version | [string](#string) |  | The version of the file being executed (e.g., &#34;0001&#34;). |
| file_path | [string](#string) |  | The file path within the release (e.g., &#34;2.2/V0001_create_table.sql&#34;). |






<a name="bytebase-v1-TaskRunLogEntry-RetryInfo"></a>

### TaskRunLogEntry.RetryInfo
Retry information for failed operations.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| error | [string](#string) |  | The error that triggered the retry. |
| retry_count | [int32](#int32) |  | Current retry attempt number. |
| maximum_retries | [int32](#int32) |  | Maximum number of retries allowed. |






<a name="bytebase-v1-TaskRunLogEntry-SchemaDump"></a>

### TaskRunLogEntry.SchemaDump
Schema dump operation details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the schema dump started. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the schema dump ended. |
| error | [string](#string) |  | Error message if the schema dump failed. |






<a name="bytebase-v1-TaskRunLogEntry-TransactionControl"></a>

### TaskRunLogEntry.TransactionControl
Transaction control operation details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [TaskRunLogEntry.TransactionControl.Type](#bytebase-v1-TaskRunLogEntry-TransactionControl-Type) |  | The type of transaction control. |
| error | [string](#string) |  | Error message if the operation failed. |






<a name="bytebase-v1-TaskRunSession"></a>

### TaskRunSession



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun}/session |
| postgres | [TaskRunSession.Postgres](#bytebase-v1-TaskRunSession-Postgres) |  | PostgreSQL session information. |






<a name="bytebase-v1-TaskRunSession-Postgres"></a>

### TaskRunSession.Postgres
PostgreSQL session information.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| session | [TaskRunSession.Postgres.Session](#bytebase-v1-TaskRunSession-Postgres-Session) |  | `session` is the session of the task run executing commands. |
| blocking_sessions | [TaskRunSession.Postgres.Session](#bytebase-v1-TaskRunSession-Postgres-Session) | repeated | `blocking_sessions` block `session`. |
| blocked_sessions | [TaskRunSession.Postgres.Session](#bytebase-v1-TaskRunSession-Postgres-Session) | repeated | `blocked_sessions` are blocked by `session`. |






<a name="bytebase-v1-TaskRunSession-Postgres-Session"></a>

### TaskRunSession.Postgres.Session
PostgreSQL session information read from `pg_stat_activity`.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| pid | [string](#string) |  | Process ID of the session. |
| blocked_by_pids | [string](#string) | repeated | PIDs of sessions blocking this session. |
| query | [string](#string) |  | Current query being executed. |
| state | [string](#string) | optional | Session state (active, idle, etc.). |
| wait_event_type | [string](#string) | optional | Wait event type if session is waiting. |
| wait_event | [string](#string) | optional | Specific wait event if session is waiting. |
| datname | [string](#string) | optional | Database name. |
| usename | [string](#string) | optional | User name. |
| application_name | [string](#string) |  | Application name. |
| client_addr | [string](#string) | optional | Client IP address. |
| client_port | [string](#string) | optional | Client port number. |
| backend_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the backend process started. |
| xact_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) | optional | When the current transaction started. |
| query_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) | optional | When the current query started. |





 


<a name="bytebase-v1-Task-Status"></a>

### Task.Status


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 | Unspecified status. |
| NOT_STARTED | 1 | Task has not started and is awaiting its turn in the deployment sequence. |
| PENDING | 2 | Task is ready to run and waiting for approval or scheduled time. |
| RUNNING | 3 | Task is currently executing. |
| DONE | 4 | Task completed successfully. |
| FAILED | 5 | Task execution failed with errors. |
| CANCELED | 6 | Task execution was canceled by a user. |
| SKIPPED | 7 | Task was skipped and will not be executed. |



<a name="bytebase-v1-Task-Type"></a>

### Task.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified task type. |
| GENERAL | 1 | General task for miscellaneous operations. |
| DATABASE_CREATE | 2 | Database creation task that creates a new database. Use payload DatabaseCreate. |
| DATABASE_MIGRATE | 3 | Database migration task that applies versioned schema changes. Use payload DatabaseUpdate. |



<a name="bytebase-v1-TaskRun-Status"></a>

### TaskRun.Status


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 | Unspecified status. |
| PENDING | 1 | Task run is queued and waiting to start execution. |
| RUNNING | 2 | Task run is currently executing. |
| DONE | 3 | Task run completed successfully. |
| FAILED | 4 | Task run execution failed with errors. |
| CANCELED | 5 | Task run execution was canceled by a user. |
| AVAILABLE | 6 | Task run is ready for immediate execution. |



<a name="bytebase-v1-TaskRunLogEntry-TransactionControl-Type"></a>

### TaskRunLogEntry.TransactionControl.Type
Transaction control type.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified type. |
| BEGIN | 1 | Begin transaction. |
| COMMIT | 2 | Commit transaction. |
| ROLLBACK | 3 | Rollback transaction. |



<a name="bytebase-v1-TaskRunLogEntry-Type"></a>

### TaskRunLogEntry.Type
The type of log entry.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified type. |
| SCHEMA_DUMP | 1 | Schema dump operation. |
| COMMAND_EXECUTE | 2 | Command execution. |
| DATABASE_SYNC | 3 | Database synchronization. |
| TRANSACTION_CONTROL | 5 | Transaction control (BEGIN, COMMIT, ROLLBACK). |
| PRIOR_BACKUP | 6 | Prior backup operation. |
| RETRY_INFO | 7 | Retry information. |
| COMPUTE_DIFF | 8 | Schema diff computation. |
| RELEASE_FILE_EXECUTE | 9 | Release file execution. |
| GHOST_MIGRATION | 10 | gh-ost online migration. |


 

 


<a name="bytebase-v1-RolloutService"></a>

### RolloutService
RolloutService manages the execution of deployment plans.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetRollout | [GetRolloutRequest](#bytebase-v1-GetRolloutRequest) | [Rollout](#bytebase-v1-Rollout) | Retrieves a rollout by its plan name. Permissions required: bb.rollouts.get |
| ListRollouts | [ListRolloutsRequest](#bytebase-v1-ListRolloutsRequest) | [ListRolloutsResponse](#bytebase-v1-ListRolloutsResponse) | Lists rollouts in a project. Permissions required: bb.rollouts.list |
| CreateRollout | [CreateRolloutRequest](#bytebase-v1-CreateRolloutRequest) | [Rollout](#bytebase-v1-Rollout) | Creates a new rollout for a plan. Permissions required: bb.rollouts.create |
| ListTaskRuns | [ListTaskRunsRequest](#bytebase-v1-ListTaskRunsRequest) | [ListTaskRunsResponse](#bytebase-v1-ListTaskRunsResponse) | Lists task run executions for a task. Permissions required: bb.taskRuns.list |
| GetTaskRun | [GetTaskRunRequest](#bytebase-v1-GetTaskRunRequest) | [TaskRun](#bytebase-v1-TaskRun) | Retrieves a task run by name. Permissions required: bb.taskRuns.list |
| GetTaskRunLog | [GetTaskRunLogRequest](#bytebase-v1-GetTaskRunLogRequest) | [TaskRunLog](#bytebase-v1-TaskRunLog) | Retrieves execution logs for a task run. Permissions required: bb.taskRuns.list |
| GetTaskRunSession | [GetTaskRunSessionRequest](#bytebase-v1-GetTaskRunSessionRequest) | [TaskRunSession](#bytebase-v1-TaskRunSession) | Retrieves database session information for a running task. Permissions required: bb.taskRuns.list |
| BatchRunTasks | [BatchRunTasksRequest](#bytebase-v1-BatchRunTasksRequest) | [BatchRunTasksResponse](#bytebase-v1-BatchRunTasksResponse) | Executes multiple tasks in a rollout stage. Permissions required: bb.taskRuns.create (or user with rollout policy role for the environment) |
| BatchSkipTasks | [BatchSkipTasksRequest](#bytebase-v1-BatchSkipTasksRequest) | [BatchSkipTasksResponse](#bytebase-v1-BatchSkipTasksResponse) | Skips multiple tasks in a rollout stage. Permissions required: bb.taskRuns.create (or user with rollout policy role for the environment) |
| BatchCancelTaskRuns | [BatchCancelTaskRunsRequest](#bytebase-v1-BatchCancelTaskRunsRequest) | [BatchCancelTaskRunsResponse](#bytebase-v1-BatchCancelTaskRunsResponse) | Cancels multiple task runs. PENDING and AVAILABLE task runs are moved to CANCELED synchronously. RUNNING task runs receive a best-effort cancellation request and may continue running if the request is missed or the executor does not stop. The response does not report which task runs were actually canceled. Permissions required: bb.taskRuns.create (or user with rollout policy role for the environment) |
| PreviewTaskRunRollback | [PreviewTaskRunRollbackRequest](#bytebase-v1-PreviewTaskRunRollbackRequest) | [PreviewTaskRunRollbackResponse](#bytebase-v1-PreviewTaskRunRollbackResponse) | Generates rollback SQL for a completed task run. Permissions required: bb.taskRuns.list |

 



<a name="v1_query_history_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/query_history_service.proto



<a name="bytebase-v1-GetQueryHistoryRequest"></a>

### GetQueryHistoryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the query history to retrieve. Format: projects/{project}/queryHistories/{id} |






<a name="bytebase-v1-ListQueryHistoriesRequest"></a>

### ListQueryHistoriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent project whose query histories are listed. Format: projects/{project} Use &#34;projects/-&#34; to list query histories across all projects (https://google.aip.dev/159); this requires the bb.queryHistories.list permission on the workspace. |
| page_size | [int32](#int32) |  | The maximum number of histories to return. The service may return fewer than this value. If unspecified, at most 10 history entries will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListQueryHistories` call. Provide this to retrieve the subsequent page. |
| filter | [string](#string) |  | Filter is the filter to apply on the list query histories. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - creator: the user full name in &#34;users/{email}&#34; format, support &#34;==&#34; operator.

For example: creator == &#34;users/{email}&#34; |






<a name="bytebase-v1-ListQueryHistoriesResponse"></a>

### ListQueryHistoriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| query_histories | [QueryHistory](#bytebase-v1-QueryHistory) | repeated | The list of query histories. |
| next_page_token | [string](#string) |  | A token to retrieve next page of history. Pass this value in the page_token field in the subsequent call to `ListQueryHistories` method to retrieve the next page of history. |






<a name="bytebase-v1-QueryHistory"></a>

### QueryHistory



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name for the query history. Format: projects/{project}/queryHistories/{id} |
| database | [string](#string) |  | The database name to execute the query. Format: instances/{instance}/databases/{databaseName} or projects/{project}/instances/{instance}/databases/{databaseName} |
| creator | [string](#string) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| statement | [string](#string) |  |  |
| error | [string](#string) | optional |  |
| duration | [google.protobuf.Duration](#google-protobuf-Duration) |  |  |
| type | [QueryHistory.Type](#bytebase-v1-QueryHistory-Type) |  |  |






<a name="bytebase-v1-SearchQueryHistoriesRequest"></a>

### SearchQueryHistoriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent project to search query histories in. Format: projects/{project} The AIP-159 wildcard &#34;projects/-&#34; is not supported; use ListQueryHistories for cross-project reads. |
| page_size | [int32](#int32) |  | The maximum number of histories to return. The service may return fewer than this value. If unspecified, at most 10 history entries will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListQueryHistory` call. Provide this to retrieve the subsequent page. |
| filter | [string](#string) |  | Filter is the filter to apply on the search query history The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - project: the project full name in &#34;projects/{id}&#34; format, support &#34;==&#34; operator. - database: the database full name in &#34;instances/{id}/databases/{name}&#34; or &#34;projects/{project}/instances/{id}/databases/{name}&#34; format, support &#34;==&#34; operator. - instance: the instance full name in &#34;instances/{id}&#34; or &#34;projects/{project}/instances/{id}&#34; format, support &#34;==&#34; operator. - type: the type, should be &#34;QUERY&#34; or &#34;EXPORT&#34;, support &#34;==&#34; operator. - statement: the SQL statement, support &#34;==&#34; and &#34;.contains()&#34; operators.

For example: project == &#34;projects/{project}&#34; database == &#34;instances/{instance}/databases/{database}&#34; instance == &#34;instances/{instance}&#34; type == &#34;QUERY&#34; type == &#34;EXPORT&#34; statement == &#34;SELECT 1;&#34; statement.contains(&#34;select&#34;) type == &#34;QUERY&#34; &amp;&amp; statement.contains(&#34;select&#34;) |






<a name="bytebase-v1-SearchQueryHistoriesResponse"></a>

### SearchQueryHistoriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| query_histories | [QueryHistory](#bytebase-v1-QueryHistory) | repeated | The list of history. |
| next_page_token | [string](#string) |  | A token to retrieve next page of history. Pass this value in the page_token field in the subsequent call to `ListQueryHistory` method to retrieve the next page of history. |





 


<a name="bytebase-v1-QueryHistory-Type"></a>

### QueryHistory.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified query history type. |
| QUERY | 1 | Query execution for data retrieval. |
| EXPORT | 2 | Data export operation to file. |


 

 


<a name="bytebase-v1-QueryHistoryService"></a>

### QueryHistoryService
QueryHistoryService manages query history records of SQL Editor queries and exports.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| SearchQueryHistories | [SearchQueryHistoriesRequest](#bytebase-v1-SearchQueryHistoriesRequest) | [SearchQueryHistoriesResponse](#bytebase-v1-SearchQueryHistoriesResponse) | SearchQueryHistories searches query histories for the caller. Permissions required: None (only returns caller&#39;s own query histories) |
| ListQueryHistories | [ListQueryHistoriesRequest](#bytebase-v1-ListQueryHistoriesRequest) | [ListQueryHistoriesResponse](#bytebase-v1-ListQueryHistoriesResponse) | ListQueryHistories lists query histories of all users in a project. Results are ordered by create time descending (newest first). Permissions required: bb.queryHistories.list |
| GetQueryHistory | [GetQueryHistoryRequest](#bytebase-v1-GetQueryHistoryRequest) | [QueryHistory](#bytebase-v1-QueryHistory) | GetQueryHistory gets a single query history for the caller. Permissions required: None (only returns the caller&#39;s own query history) |

 



<a name="v1_sql_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/sql_service.proto



<a name="bytebase-v1-AdminExecuteRequest"></a>

### AdminExecuteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the instance name to execute the query against. Format: instances/{instance}/databases/{databaseName} or projects/{project}/instances/{instance}/databases/{databaseName} |
| statement | [string](#string) |  | The SQL statement to execute. |
| limit | [int32](#int32) |  | The maximum number of rows to return. |
| schema | [string](#string) | optional | The default schema to execute the statement. Equals to the current schema in Oracle and search path in Postgres. |
| container | [string](#string) | optional | Container is the container name to execute the query against, used for CosmosDB only. |






<a name="bytebase-v1-AdminExecuteResponse"></a>

### AdminExecuteResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [QueryResult](#bytebase-v1-QueryResult) | repeated | The query results. |






<a name="bytebase-v1-Advice"></a>

### Advice



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [Advice.Level](#bytebase-v1-Advice-Level) |  | The advice level. |
| code | [int32](#int32) |  | The advice code. |
| title | [string](#string) |  | The advice title. |
| content | [string](#string) |  | The advice content. |
| start_position | [Position](#bytebase-v1-Position) |  | The start_position is inclusive and the end_position is exclusive. TODO: use range instead |
| end_position | [Position](#bytebase-v1-Position) |  |  |
| rule_type | [Advice.RuleType](#bytebase-v1-Advice-RuleType) |  | The type of linting rule that generated this advice. |






<a name="bytebase-v1-ExportRequest"></a>

### ExportRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the resource name to execute the export against. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| statement | [string](#string) |  | The SQL statement to execute. |
| limit | [int32](#int32) |  | The maximum number of rows to return. |
| format | [ExportFormat](#bytebase-v1-ExportFormat) |  | The export format. |
| admin | [bool](#bool) |  | The admin is used for workspace owner and DBA for exporting data from SQL Editor Admin mode. The exported data is not masked. |
| password | [string](#string) |  | The zip password provide by users. |
| data_source_id | [string](#string) |  | The id of data source. If omitted, Export resolves the data source server-side by using the single read-only data source when exactly one exists, or the admin data source otherwise. It can also be set explicitly to export from the admin data source or a specific read-only data source. |
| schema | [string](#string) | optional | The default schema to search objects. Equals to the current schema in Oracle and search path in Postgres. |
| container | [string](#string) | optional | Container is the container name to execute the query against, used for CosmosDB only. |
| destination | [ExportDestination](#bytebase-v1-ExportDestination) |  | Where the export goes. A destination the workspace query data policy does not allow is rejected with FAILED_PRECONDITION. |






<a name="bytebase-v1-ExportResponse"></a>

### ExportResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  | The export file content. |
| applied_access_grant | [string](#string) |  | The just-in-time access grant applied to this export, if any. Format: projects/{project}/accessGrants/{accessGrant}. Empty when the user was authorized through normal ACL rather than a grant. |
| uri | [string](#string) |  | Set when the export was sent to an export destination: the absolute location of the folder or key prefix created for this export, for example https://… for SharePoint or s3://bucket/prefix for S3. content is then empty. |






<a name="bytebase-v1-MaskingReason"></a>

### MaskingReason



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| semantic_type_id | [string](#string) |  | The semantic type that triggered masking (e.g., &#34;bb.national_id&#34;, &#34;bb.email&#34;, &#34;bb.phone&#34;). |
| semantic_type_title | [string](#string) |  | Human-readable semantic type title. |
| masking_rule_id | [string](#string) |  | The masking rule ID that matched (if applicable). |
| algorithm | [string](#string) |  | The masking algorithm used. |
| context | [string](#string) |  | Additional context (e.g., &#34;Matched global rule: PII Protection&#34;). |
| classification_level | [int32](#int32) |  | The classification level that triggered masking. |
| semantic_type_icon | [string](#string) |  | Icon associated with the semantic type (if any). |






<a name="bytebase-v1-QueryOption"></a>

### QueryOption



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| redis_run_commands_on | [QueryOption.RedisRunCommandsOn](#bytebase-v1-QueryOption-RedisRunCommandsOn) |  |  |
| explain_format | [QueryOption.ExplainFormat](#bytebase-v1-QueryOption-ExplainFormat) |  | Which explain output the caller wants, for an explain request.

Leave it unspecified for the engine&#39;s own default, which is the only output most engines have. Naming a format an engine cannot produce is INVALID_ARGUMENT rather than a silent fallback, as is any explain request against an engine that has no explain at all. |






<a name="bytebase-v1-QueryRequest"></a>

### QueryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the database resource name to execute the query against. Format: instances/{instance}/databases/{databaseName} or projects/{project}/instances/{instance}/databases/{databaseName} |
| statement | [string](#string) |  | The SQL statement to execute. |
| limit | [int32](#int32) |  | The maximum number of rows to return. |
| data_source_id | [string](#string) |  | The id of data source. If omitted, Query resolves the data source server-side by using the single read-only data source when exactly one exists, or the admin data source otherwise. It can also be set explicitly to query the admin data source or a specific read-only data source. |
| explain | [bool](#bool) |  | Explain the statement. |
| schema | [string](#string) | optional | The default schema to search objects. Equals to the current schema in Oracle and search path in Postgres. |
| query_option | [QueryOption](#bytebase-v1-QueryOption) |  |  |
| container | [string](#string) | optional | Container is the container name to execute the query against, used for CosmosDB only. |






<a name="bytebase-v1-QueryResponse"></a>

### QueryResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [QueryResult](#bytebase-v1-QueryResult) | repeated | The query results. |
| applied_access_grant | [string](#string) |  | The just-in-time access grant applied to this query, if any. Format: projects/{project}/accessGrants/{accessGrant}. Empty when the user was authorized through normal ACL rather than a grant. |






<a name="bytebase-v1-QueryResult"></a>

### QueryResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column_names | [string](#string) | repeated | Column names of the query result. |
| column_type_names | [string](#string) | repeated | Column types of the query result. The types come from the Golang SQL driver. |
| rows | [QueryRow](#bytebase-v1-QueryRow) | repeated | Rows of the query result. |
| rows_count | [int64](#int64) |  |  |
| error | [string](#string) |  | The error message if the query failed. |
| latency | [google.protobuf.Duration](#google-protobuf-Duration) |  | The time it takes to execute the query. |
| statement | [string](#string) |  | The query statement for the result. |
| postgres_error | [QueryResult.PostgresError](#bytebase-v1-QueryResult-PostgresError) |  |  |
| syntax_error | [QueryResult.SyntaxError](#bytebase-v1-QueryResult-SyntaxError) |  |  |
| permission_denied | [PermissionDeniedDetail](#bytebase-v1-PermissionDeniedDetail) |  |  |
| command_error | [QueryResult.CommandError](#bytebase-v1-QueryResult-CommandError) |  |  |
| masking_refusal | [QueryResult.MaskingRefusal](#bytebase-v1-QueryResult-MaskingRefusal) |  |  |
| messages | [QueryResult.Message](#bytebase-v1-QueryResult-Message) | repeated | Informational or debug messages returned by the database engine during query execution. Examples include PostgreSQL&#39;s RAISE NOTICE, MSSQL&#39;s PRINT, or Oracle&#39;s DBMS_OUTPUT.PUT_LINE. |
| masked | [MaskingReason](#bytebase-v1-MaskingReason) | repeated | Masking reasons for each column (empty for non-masked columns). |
| query_plan | [QueryResult.QueryPlan](#bytebase-v1-QueryResult-QueryPlan) |  | Set when the result is a query plan. Unset for any other result. |






<a name="bytebase-v1-QueryResult-CommandError"></a>

### QueryResult.CommandError
Permission denied with resource information or disallowed command_type.
Either resources or command_type is available.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| command_type | [QueryResult.CommandError.Type](#bytebase-v1-QueryResult-CommandError-Type) |  | Disallowed command_type. |






<a name="bytebase-v1-QueryResult-MaskingRefusal"></a>

### QueryResult.MaskingRefusal
Data masking refuses the statement, since the rows its conditions select
would tell about masked values. An access grant that unmasks lifts it,
unless databases is empty.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| reason | [QueryResult.MaskingRefusal.Reason](#bytebase-v1-QueryResult-MaskingRefusal-Reason) |  |  |
| objects | [string](#string) | repeated | The masked columns the conditions use, or the tables and views whose columns cannot be traced: dot-separated names to show, not to parse. Empty when Bytebase cannot name them, and always for document databases, where the error of the result names the field. |
| databases | [string](#string) | repeated | The databases an access grant for the statement must target: the one it runs on, then the others it names in the same project. This is not every database it reads: those of other projects and those Bytebase does not manage are left out. Empty when no grant can cover the statement as it ran: a grant takes read-only statements alone, and one that ran after others of its script may read something else by itself. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |






<a name="bytebase-v1-QueryResult-Message"></a>

### QueryResult.Message



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| level | [QueryResult.Message.Level](#bytebase-v1-QueryResult-Message-Level) |  |  |
| content | [string](#string) |  |  |






<a name="bytebase-v1-QueryResult-PostgresError"></a>

### QueryResult.PostgresError
refer https://www.postgresql.org/docs/11/protocol-error-fields.html
for field description.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| severity | [string](#string) |  |  |
| code | [string](#string) |  |  |
| message | [string](#string) |  |  |
| detail | [string](#string) |  |  |
| hint | [string](#string) |  |  |
| position | [int32](#int32) |  |  |
| internal_position | [int32](#int32) |  |  |
| internal_query | [string](#string) |  |  |
| where | [string](#string) |  |  |
| schema_name | [string](#string) |  |  |
| table_name | [string](#string) |  |  |
| column_name | [string](#string) |  |  |
| data_type_name | [string](#string) |  |  |
| constraint_name | [string](#string) |  |  |
| file | [string](#string) |  |  |
| line | [int32](#int32) |  |  |
| routine | [string](#string) |  |  |






<a name="bytebase-v1-QueryResult-QueryPlan"></a>

### QueryResult.QueryPlan
A query plan the result carries: in its rows, or beside them.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| format | [QueryOption.ExplainFormat](#bytebase-v1-QueryOption-ExplainFormat) |  |  |
| executed | [bool](#bool) |  | Whether producing the plan executed the statement, as EXPLAIN ANALYZE does. |
| content | [string](#string) |  | The plan itself, where the engine states it beside the result rather than in the result&#39;s rows. BigQuery reports the stages its job ran in the job&#39;s own statistics, so one result carries the query&#39;s data and the plan of the run that produced it. Empty when the plan is the rows, which is every other engine. Omitted from the audit log, as the rows are: the statement is what an audit reads. |






<a name="bytebase-v1-QueryResult-SyntaxError"></a>

### QueryResult.SyntaxError
Syntax error with position information for editor highlighting


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_position | [Position](#bytebase-v1-Position) |  | Position information for highlighting in editor |






<a name="bytebase-v1-QueryRow"></a>

### QueryRow



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| values | [RowValue](#bytebase-v1-RowValue) | repeated | Row values of the query result. |






<a name="bytebase-v1-RowValue"></a>

### RowValue



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| null_value | [google.protobuf.NullValue](#google-protobuf-NullValue) |  |  |
| bool_value | [bool](#bool) |  |  |
| bytes_value | [bytes](#bytes) |  |  |
| double_value | [double](#double) |  |  |
| float_value | [float](#float) |  |  |
| int32_value | [int32](#int32) |  |  |
| int64_value | [int64](#int64) |  |  |
| string_value | [string](#string) |  |  |
| uint32_value | [uint32](#uint32) |  |  |
| uint64_value | [uint64](#uint64) |  |  |
| value_value | [google.protobuf.Value](#google-protobuf-Value) |  | value_value is used for Spanner and TUPLE ARRAY MAP in Clickhouse only. |
| timestamp_value | [RowValue.Timestamp](#bytebase-v1-RowValue-Timestamp) |  | timestamp_value is used for the timestamp without time zone data type, meaning it only includes the timestamp without any time zone or location info. Although it may be expressed as a UTC value, it should be seen as a timestamp missing location context. |
| timestamp_tz_value | [RowValue.TimestampTZ](#bytebase-v1-RowValue-TimestampTZ) |  | timestamp_tz_value is used for the timestamptz data type, which accurately represents the timestamp with location information. |






<a name="bytebase-v1-RowValue-Timestamp"></a>

### RowValue.Timestamp



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| google_timestamp | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| accuracy | [int32](#int32) |  | The accuracy is the number of digits after the decimal point. |






<a name="bytebase-v1-RowValue-TimestampTZ"></a>

### RowValue.TimestampTZ



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| google_timestamp | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| zone | [string](#string) |  | Zone is the time zone abbreviations in timezone database such as &#34;PDT&#34;, &#34;PST&#34;. https://en.wikipedia.org/wiki/List_of_tz_database_time_zones We retrieve the time zone information from the timestamptz field in the database. A timestamp is in UTC or epoch time, and with zone info, we can convert it to a local time string. Zone and offset are returned by time.Time.Zone() |
| offset | [int32](#int32) |  | The offset is in seconds east of UTC |
| accuracy | [int32](#int32) |  |  |





 


<a name="bytebase-v1-Advice-Level"></a>

### Advice.Level
Level represents the severity level of the advice.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ADVICE_LEVEL_UNSPECIFIED | 0 | Unspecified advice level. |
| SUCCESS | 1 | Success status indicating the check passed without issues. |
| WARNING | 2 | Warning status indicating potential issues that should be reviewed. |
| ERROR | 3 | Error status indicating critical issues that must be addressed. |



<a name="bytebase-v1-Advice-RuleType"></a>

### Advice.RuleType
RuleType indicates the source of the linting rule.

| Name | Number | Description |
| ---- | ------ | ----------- |
| RULE_TYPE_UNSPECIFIED | 0 | Unspecified rule type. |
| PARSER_BASED | 1 | Parser-based rule enforced by the built-in SQL parser. These are non-configurable, mandatory checks for schema health. |
| AI_POWERED | 2 | AI-powered rule defined by user in natural language. These are custom, flexible checks powered by AI models. |



<a name="bytebase-v1-QueryOption-ExplainFormat"></a>

### QueryOption.ExplainFormat
The output format of a query plan.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXPLAIN_FORMAT_UNSPECIFIED | 0 | The engine&#39;s default: PostgreSQL EXPLAIN, SQL Server SHOWPLAN_ALL. On a result, a default the server could not resolve, as when MySQL follows the session&#39;s explain_format; read such a plan as text. |
| TEXT | 1 | The human-readable plan. PostgreSQL: EXPLAIN (FORMAT TEXT). SQL Server: SHOWPLAN_ALL. |
| JSON | 2 | The plan tree as JSON. PostgreSQL: EXPLAIN (FORMAT JSON). |
| XML | 3 | The plan tree as XML. PostgreSQL: EXPLAIN (FORMAT XML). SQL Server: SHOWPLAN_XML. |
| YAML | 4 | The plan tree as YAML. PostgreSQL: EXPLAIN (FORMAT YAML). |



<a name="bytebase-v1-QueryOption-RedisRunCommandsOn"></a>

### QueryOption.RedisRunCommandsOn


| Name | Number | Description |
| ---- | ------ | ----------- |
| REDIS_RUN_COMMANDS_ON_UNSPECIFIED | 0 | UNSPECIFIED defaults to SINGLE_NODE. |
| SINGLE_NODE | 1 | Execute Redis commands on a single node in the cluster. |
| ALL_NODES | 2 | Execute Redis commands on all nodes in the cluster for cluster-wide operations. |



<a name="bytebase-v1-QueryResult-CommandError-Type"></a>

### QueryResult.CommandError.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| DDL | 1 |  |
| DML | 2 |  |
| NON_READ_ONLY | 3 |  |



<a name="bytebase-v1-QueryResult-MaskingRefusal-Reason"></a>

### QueryResult.MaskingRefusal.Reason


| Name | Number | Description |
| ---- | ------ | ----------- |
| REASON_UNSPECIFIED | 0 |  |
| MASKED_CONDITION | 1 | The conditions use masked columns or fields. |
| UNTRACED_COLUMNS | 2 | Bytebase cannot trace the columns that the statement, or an earlier one of its script, reads, so the conditions may use masked ones. After an earlier one, the statement may need no grant when run by itself. |



<a name="bytebase-v1-QueryResult-Message-Level"></a>

### QueryResult.Message.Level


| Name | Number | Description |
| ---- | ------ | ----------- |
| LEVEL_UNSPECIFIED | 0 | Unspecified message level. |
| INFO | 1 | Informational message. |
| WARNING | 2 | Warning message indicating potential issues. |
| DEBUG | 3 | Debug message for development and troubleshooting. |
| LOG | 4 | General log message. |
| NOTICE | 5 | Notice message for important information. |
| EXCEPTION | 6 | Exception message indicating error conditions. |


 

 


<a name="bytebase-v1-SQLService"></a>

### SQLService
SQLService executes SQL queries and manages query operations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| Query | [QueryRequest](#bytebase-v1-QueryRequest) | [QueryResponse](#bytebase-v1-QueryResponse) | Executes a read-only SQL query against a database. Permissions required: bb.databases.get |
| AdminExecute | [AdminExecuteRequest](#bytebase-v1-AdminExecuteRequest) stream | [AdminExecuteResponse](#bytebase-v1-AdminExecuteResponse) stream | Executes SQL with admin privileges via streaming connection. Permissions required: bb.sql.admin |
| SearchQueryHistories | [SearchQueryHistoriesRequest](#bytebase-v1-SearchQueryHistoriesRequest) | [SearchQueryHistoriesResponse](#bytebase-v1-SearchQueryHistoriesResponse) | Deprecated: use QueryHistoryService.SearchQueryHistories instead. Delegating alias kept for upgrade transition; will be removed in a future release. No HTTP binding: the REST route is served by QueryHistoryService. Permissions required: None (only returns caller&#39;s own query histories) |
| ListQueryHistories | [ListQueryHistoriesRequest](#bytebase-v1-ListQueryHistoriesRequest) | [ListQueryHistoriesResponse](#bytebase-v1-ListQueryHistoriesResponse) | Deprecated: use QueryHistoryService.ListQueryHistories instead. Delegating alias kept for upgrade transition; will be removed in a future release. No HTTP binding: the REST route is served by QueryHistoryService. Permissions required: bb.queryHistories.list |
| GetQueryHistory | [GetQueryHistoryRequest](#bytebase-v1-GetQueryHistoryRequest) | [QueryHistory](#bytebase-v1-QueryHistory) | Deprecated: use QueryHistoryService.GetQueryHistory instead. Delegating alias kept for upgrade transition; will be removed in a future release. No HTTP binding: the REST route is served by QueryHistoryService. Permissions required: None (only returns the caller&#39;s own query history) |
| Export | [ExportRequest](#bytebase-v1-ExportRequest) | [ExportResponse](#bytebase-v1-ExportResponse) | Exports query results to a file format. Permissions required: bb.databases.get, and bb.sql.export on the data the statement reads. An active access grant with export=true for the statement satisfies bb.sql.export on its target databases. |

 



<a name="v1_plan_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/plan_service.proto



<a name="bytebase-v1-CancelPlanCheckRunRequest"></a>

### CancelPlanCheckRunRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the plan check run to cancel. Format: projects/{project}/plans/{plan}/planCheckRun |






<a name="bytebase-v1-CancelPlanCheckRunResponse"></a>

### CancelPlanCheckRunResponse







<a name="bytebase-v1-CreatePlanRequest"></a>

### CreatePlanRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent project where this plan will be created. Format: projects/{project} |
| plan | [Plan](#bytebase-v1-Plan) |  | The plan to create. |






<a name="bytebase-v1-GetPlanCheckRunRequest"></a>

### GetPlanCheckRunRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the plan check run to retrieve. Format: projects/{project}/plans/{plan}/planCheckRun |






<a name="bytebase-v1-GetPlanRequest"></a>

### GetPlanRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the plan to retrieve. Format: projects/{project}/plans/{plan} |






<a name="bytebase-v1-ListPlansRequest"></a>

### ListPlansRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of plans. Format: projects/{project} Use &#34;projects/-&#34; to list all plans from all projects. |
| page_size | [int32](#int32) |  | The maximum number of plans to return. The service may return fewer than this value. If unspecified, at most 10 plans will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListPlans` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListPlans` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter plans returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - creator: the plan creator full name in &#34;users/{email or id}&#34; format, support &#34;==&#34; operator. - create_time: the plan create time in &#34;2006-01-02T15:04:05Z07:00&#34; format, support &#34;&gt;=&#34; or &#34;&lt;=&#34; operator. - has_rollout: whether the plan has rollout, support &#34;==&#34; operator, the value should be &#34;true&#34; or &#34;false&#34;. - title: the plan title, support &#34;==&#34; operator for exact match and &#34;.contains()&#34; operator for case-insensitive substring match. - spec_type: the plan spec config type, support &#34;==&#34; operator, the value should be &#34;create_database_config&#34; or &#34;change_database_config&#34;. - state: the plan state, support &#34;==&#34; operator, the value should be &#34;ACTIVE&#34; or &#34;DELETED&#34;. - has_release: whether a spec references a release, support &#34;==&#34; operator, the value should be &#34;true&#34; or &#34;false&#34;. - release: the release a spec references, in &#34;projects/{project}/releases/{release}&#34; format, support &#34;==&#34; operator. - task_status: the current status of any task in the plan, support &#34;in&#34; operator, the values should be Task.Status values except STATUS_UNSPECIFIED.

For example: creator == &#34;users/ed@bytebase.com&#34; &amp;&amp; create_time &gt;= &#34;2025-01-02T15:04:05Z07:00&#34; title == &#34;My Plan&#34; title.contains(&#34;database migration&#34;) spec_type == &#34;change_database_config&#34; state == &#34;ACTIVE&#34; has_release == true &amp;&amp; task_status in [&#34;FAILED&#34;, &#34;RUNNING&#34;] release == &#34;projects/my-project/releases/release_20260115-RC00&#34; |






<a name="bytebase-v1-ListPlansResponse"></a>

### ListPlansResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plans | [Plan](#bytebase-v1-Plan) | repeated | The plans from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-Plan"></a>

### Plan



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the plan. `plan` is a system generated ID. Format: projects/{project}/plans/{plan} |
| state | [State](#bytebase-v1-State) |  | The state of the plan. |
| issue | [string](#string) |  | The issue associated with the plan. Can be empty. Format: projects/{project}/issues/{issue} |
| title | [string](#string) |  | The title of the plan. |
| description | [string](#string) |  | The description of the plan. |
| specs | [Plan.Spec](#bytebase-v1-Plan-Spec) | repeated | The deployment specs for the plan. |
| creator | [string](#string) |  | Format: users/hello@world.com |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| plan_check_run_status_count | [Plan.PlanCheckRunStatusCountEntry](#bytebase-v1-Plan-PlanCheckRunStatusCountEntry) | repeated | The status count of the latest plan check runs. Keys are: - SUCCESS - WARNING - ERROR - RUNNING |
| has_rollout | [bool](#bool) |  | Whether the plan has started the rollout. |
| approval_status | [ApprovalStatus](#bytebase-v1-ApprovalStatus) |  | The approval status of the linked issue. Unspecified when no linked issue exists or the linked issue is a draft. |
| rollout_stage_summaries | [Plan.RolloutStageSummary](#bytebase-v1-Plan-RolloutStageSummary) | repeated | Per-stage rollout status summary. Ordered by environment deployment order. Empty when no rollout exists. |
| issue_status | [IssueStatus](#bytebase-v1-IssueStatus) |  | The lifecycle status of the linked issue. Unspecified when no linked issue exists. |
| last_plan_editor | [string](#string) |  | The user who last created or updated the Plan specs. Format: users/hello@world.com. For legacy Plans without stored attribution, this falls back to the Plan creator. |






<a name="bytebase-v1-Plan-ChangeDatabaseConfig"></a>

### Plan.ChangeDatabaseConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| targets | [string](#string) | repeated | The list of targets. Multi-database format: [instances/{instance-id}/databases/{database-name}]. Single database group format: [projects/{project}/databaseGroups/{databaseGroup}]. |
| sheet | [string](#string) |  | The resource name of the sheet. Format: projects/{project}/sheets/{sheet} |
| release | [string](#string) |  | The resource name of the release. Format: projects/{project}/releases/{release} |
| enable_prior_backup | [bool](#bool) |  | If set, a backup of the modified data will be created automatically before any changes are applied. |






<a name="bytebase-v1-Plan-CreateDatabaseConfig"></a>

### Plan.CreateDatabaseConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [string](#string) |  | The resource name of the instance on which the database is created. Format: instances/{instance} or projects/{project}/instances/{instance} |
| database | [string](#string) |  | The name of the database to create. |
| table | [string](#string) |  | table is the name of the table, if it is not empty, Bytebase should create a table after creating the database. For example, in MongoDB, it only creates the database when we first store data in that database. |
| character_set | [string](#string) |  | character_set is the character set of the database. |
| collation | [string](#string) |  | collation is the collation of the database. |
| cluster | [string](#string) |  | cluster is the cluster of the database. This is only applicable to ClickHouse for &#34;ON CLUSTER &lt;&lt;cluster&gt;&gt;&#34;. |
| owner | [string](#string) |  | owner is the owner of the database. This is only applicable to Postgres for &#34;WITH OWNER &lt;&lt;owner&gt;&gt;&#34;. |
| environment | [string](#string) |  | The environment resource. Format: environments/prod where prod is the environment resource ID. |






<a name="bytebase-v1-Plan-PlanCheckRunStatusCountEntry"></a>

### Plan.PlanCheckRunStatusCountEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [int32](#int32) |  |  |






<a name="bytebase-v1-Plan-RolloutStageSummary"></a>

### Plan.RolloutStageSummary



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| stage | [string](#string) |  | The stage resource name. Format: projects/{project}/plans/{plan}/rollout/stages/{stage} |
| task_status_counts | [Plan.TaskStatusCount](#bytebase-v1-Plan-TaskStatusCount) | repeated | Task status counts for this stage. |






<a name="bytebase-v1-Plan-Spec"></a>

### Plan.Spec



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | A UUID4 string that uniquely identifies the Spec. |
| create_database_config | [Plan.CreateDatabaseConfig](#bytebase-v1-Plan-CreateDatabaseConfig) |  |  |
| change_database_config | [Plan.ChangeDatabaseConfig](#bytebase-v1-Plan-ChangeDatabaseConfig) |  |  |






<a name="bytebase-v1-Plan-TaskStatusCount"></a>

### Plan.TaskStatusCount



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [Task.Status](#bytebase-v1-Task-Status) |  | The task status. |
| count | [int32](#int32) |  | The number of tasks in the status. |






<a name="bytebase-v1-PlanCheckRun"></a>

### PlanCheckRun



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/plans/{plan}/planCheckRun |
| status | [PlanCheckRun.Status](#bytebase-v1-PlanCheckRun-Status) |  |  |
| results | [PlanCheckRun.Result](#bytebase-v1-PlanCheckRun-Result) | repeated |  |
| error | [string](#string) |  | error is set if the Status is FAILED. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="bytebase-v1-PlanCheckRun-Result"></a>

### PlanCheckRun.Result



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [Advice.Level](#bytebase-v1-Advice-Level) |  |  |
| title | [string](#string) |  |  |
| content | [string](#string) |  |  |
| code | [int32](#int32) |  |  |
| target | [string](#string) |  | Target identification for consolidated results. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| type | [PlanCheckRun.Result.Type](#bytebase-v1-PlanCheckRun-Result-Type) |  |  |
| sheet_sha256 | [string](#string) |  | The content hash of the SQL sheet the result checked, which tells apart the plan&#39;s changes that target the same database. Empty for a result stored before it was recorded. |
| sql_summary_report | [PlanCheckRun.Result.SqlSummaryReport](#bytebase-v1-PlanCheckRun-Result-SqlSummaryReport) |  |  |
| sql_review_report | [PlanCheckRun.Result.SqlReviewReport](#bytebase-v1-PlanCheckRun-Result-SqlReviewReport) |  |  |






<a name="bytebase-v1-PlanCheckRun-Result-SqlReviewReport"></a>

### PlanCheckRun.Result.SqlReviewReport



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_position | [Position](#bytebase-v1-Position) |  | Position of the SQL statement. |
| end_position | [Position](#bytebase-v1-Position) |  |  |






<a name="bytebase-v1-PlanCheckRun-Result-SqlSummaryReport"></a>

### PlanCheckRun.Result.SqlSummaryReport



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| statement_types | [StatementType](#bytebase-v1-StatementType) | repeated | statement_types are the types of statements that are found in the sql. |
| affected_rows | [int64](#int64) |  |  |






<a name="bytebase-v1-RunPlanChecksRequest"></a>

### RunPlanChecksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The plan to run plan checks. Format: projects/{project}/plans/{plan} |
| spec_id | [string](#string) | optional | The UUID of the specific spec to run plan checks for. This should match the spec.id field in Plan.Spec. If not set, all specs in the plan will be used. |






<a name="bytebase-v1-RunPlanChecksResponse"></a>

### RunPlanChecksResponse







<a name="bytebase-v1-UpdatePlanRequest"></a>

### UpdatePlanRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plan | [Plan](#bytebase-v1-Plan) |  | The plan to update.

The plan&#39;s `name` field is used to identify the plan to update. Format: projects/{project}/plans/{plan} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the plan is not found, a new plan will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-PlanCheckRun-Result-Type"></a>

### PlanCheckRun.Result.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| STATEMENT_ADVISE | 1 |  |
| STATEMENT_SUMMARY_REPORT | 2 |  |
| GHOST_SYNC | 3 |  |



<a name="bytebase-v1-PlanCheckRun-Status"></a>

### PlanCheckRun.Status


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 |  |
| RUNNING | 1 |  |
| DONE | 2 |  |
| FAILED | 3 |  |
| CANCELED | 4 |  |


 

 


<a name="bytebase-v1-PlanService"></a>

### PlanService
PlanService manages deployment plans for database changes.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetPlan | [GetPlanRequest](#bytebase-v1-GetPlanRequest) | [Plan](#bytebase-v1-Plan) | Retrieves a deployment plan by name. Permissions required: bb.plans.get |
| ListPlans | [ListPlansRequest](#bytebase-v1-ListPlansRequest) | [ListPlansResponse](#bytebase-v1-ListPlansResponse) | Lists deployment plans in a project. Permissions required: bb.plans.list |
| CreatePlan | [CreatePlanRequest](#bytebase-v1-CreatePlanRequest) | [Plan](#bytebase-v1-Plan) | Creates a new deployment plan. Permissions required: bb.plans.create |
| UpdatePlan | [UpdatePlanRequest](#bytebase-v1-UpdatePlanRequest) | [Plan](#bytebase-v1-Plan) | UpdatePlan updates the plan. The plan creator and the user with bb.plans.update permission on the project can update the plan. Permissions required: bb.plans.update (or creator) |
| GetPlanCheckRun | [GetPlanCheckRunRequest](#bytebase-v1-GetPlanCheckRunRequest) | [PlanCheckRun](#bytebase-v1-PlanCheckRun) | Gets the plan check run for a deployment plan. Permissions required: bb.planCheckRuns.get |
| RunPlanChecks | [RunPlanChecksRequest](#bytebase-v1-RunPlanChecksRequest) | [RunPlanChecksResponse](#bytebase-v1-RunPlanChecksResponse) | Executes validation checks on a deployment plan. Permissions required: bb.planCheckRuns.run |
| CancelPlanCheckRun | [CancelPlanCheckRunRequest](#bytebase-v1-CancelPlanCheckRunRequest) | [CancelPlanCheckRunResponse](#bytebase-v1-CancelPlanCheckRunResponse) | Cancels the plan check run for a deployment plan. Permissions required: bb.planCheckRuns.run |

 



<a name="v1_review_rule-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/review_rule.proto


 


<a name="bytebase-v1-ReviewRuleType"></a>

### ReviewRuleType
ReviewRuleType is the standard review rule set. The rules are fixed:
every project gets them without configuration, and the only setting is a
switch (see ReviewRulePolicy).

A rule id names what the rule examines. An execution check is named for
what it checks; a rule about the SQL itself carries REQUIRE or DISALLOW so
the id says which way it cuts. DISALLOW on a P1 rule means the operation
needs a person&#39;s acceptance, not that it is forbidden.

| Name | Number | Description |
| ---- | ------ | ----------- |
| REVIEW_RULE_TYPE_UNSPECIFIED | 0 |  |
| SYNTAX | 1 | P0: the statements do not parse for the target engine. It gates the other rules (see ReviewRulePolicy). |
| WALK_THROUGH | 2 | P0: applying the statements to the synced schema fails: a missing table or column, a duplicate object, or an invalid reference. |
| ONLINE_MIGRATION | 3 | P0: the change requests online migration but is not eligible. |
| PRIOR_BACKUP | 4 | P0: the change enables prior backup but the backup cannot be taken. |
| REQUIRE_IS_NULL | 5 | P0: = NULL or &lt;&gt; NULL in a predicate, which is always false. Test for NULL with IS NULL or IS NOT NULL. |
| REQUIRE_WHERE | 6 | P1: UPDATE or DELETE without WHERE. |
| DISALLOW_DROP_OBJECT | 7 | P1: dropping any object, such as a table, column, view, index, sequence, schema, database, or function. Dropping a constraint is DISALLOW_DROP_CONSTRAINT. |
| DISALLOW_TRUNCATE | 8 | P1: TRUNCATE. |
| DISALLOW_DROP_CONSTRAINT | 9 | P1: dropping a PRIMARY KEY, FOREIGN KEY, UNIQUE, or CHECK constraint. |
| DISALLOW_RENAME | 10 | P1: renaming a table, foreign table, view, materialized view, or column. |
| REQUIRE_PRIMARY_KEY | 11 | P1: the change creates a table without a primary key, or drops a primary key without adding one back. A table that already lacked a primary key before the change is not reported. |


 

 

 



<a name="v1_issue_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/issue_service.proto



<a name="bytebase-v1-ApprovalFlow"></a>

### ApprovalFlow



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| roles | [string](#string) | repeated | The roles required for approval in order. |






<a name="bytebase-v1-ApprovalTemplate"></a>

### ApprovalTemplate



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| flow | [ApprovalFlow](#bytebase-v1-ApprovalFlow) |  | The approval flow definition. |
| title | [string](#string) |  | The title of the approval template. |
| description | [string](#string) |  | The description of the approval template. |






<a name="bytebase-v1-ApproveIssueRequest"></a>

### ApproveIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the issue to add an approver. Format: projects/{project}/issues/{issue} |
| comment | [string](#string) |  | The comment explaining the approval decision. |






<a name="bytebase-v1-BatchUpdateIssuesStatusRequest"></a>

### BatchUpdateIssuesStatusRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource shared by all issues being updated. Format: projects/{project} If the operation spans parents, a dash (-) may be accepted as a wildcard. We only support updating the status of databases for now. |
| issues | [string](#string) | repeated | The list of issues to update. Format: projects/{project}/issues/{issue} |
| status | [IssueStatus](#bytebase-v1-IssueStatus) |  | The new status. |
| reason | [string](#string) |  | The reason for the status change. |






<a name="bytebase-v1-BatchUpdateIssuesStatusResponse"></a>

### BatchUpdateIssuesStatusResponse







<a name="bytebase-v1-CreateIssueCommentRequest"></a>

### CreateIssueCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The issue name Format: projects/{project}/issues/{issue} |
| issue_comment | [IssueComment](#bytebase-v1-IssueComment) |  | The comment to create. |






<a name="bytebase-v1-CreateIssueRequest"></a>

### CreateIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of issues. Format: projects/{project} |
| issue | [Issue](#bytebase-v1-Issue) |  | The issue to create. |






<a name="bytebase-v1-GetIssueCommentRequest"></a>

### GetIssueCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/issues/{issue}/issueComments/{issueComment} |






<a name="bytebase-v1-GetIssueRequest"></a>

### GetIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the issue to retrieve. Format: projects/{project}/issues/{issue} |
| force | [bool](#bool) |  | If set to true, bypass cache and fetch the latest data. |






<a name="bytebase-v1-GetReviewRunRequest"></a>

### GetReviewRunRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the review run to retrieve. Format: projects/{project}/issues/{issue}/reviewRun |






<a name="bytebase-v1-Issue"></a>

### Issue



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the issue. Format: projects/{project}/issues/{issue} |
| title | [string](#string) |  | The title of the issue. |
| description | [string](#string) |  | The description of the issue. |
| type | [Issue.Type](#bytebase-v1-Issue-Type) |  |  |
| status | [IssueStatus](#bytebase-v1-IssueStatus) |  | The status of the issue. |
| approvers | [Issue.Approver](#bytebase-v1-Issue-Approver) | repeated |  |
| approval_template | [ApprovalTemplate](#bytebase-v1-ApprovalTemplate) |  | The approval template for the issue. |
| creator | [string](#string) |  | Format: users/hello@world.com |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| plan | [string](#string) |  | The plan associated with the issue. Can be empty. Format: projects/{project}/plans/{plan} |
| role_grant | [RoleGrant](#bytebase-v1-RoleGrant) |  | Used if the issue type is ROLE_GRANT. |
| risk_level | [RiskLevel](#bytebase-v1-RiskLevel) |  | The risk level of the issue. |
| labels | [string](#string) | repeated | Labels attached to the issue for categorization and filtering. |
| approval_status | [ApprovalStatus](#bytebase-v1-ApprovalStatus) |  | The overall approval status for the issue. |
| access_grant | [string](#string) |  | The access grant associated with this issue. Format: projects/{project}/accessGrants/{access_grant} |
| draft | [bool](#bool) |  | Whether this issue is a Draft Review Issue. |






<a name="bytebase-v1-Issue-Approver"></a>

### Issue.Approver
Approvers and their approval status for the issue.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [Issue.Approver.Status](#bytebase-v1-Issue-Approver-Status) |  | The new status. |
| principal | [string](#string) |  | Format: users/hello@world.com |






<a name="bytebase-v1-IssueComment"></a>

### IssueComment
A comment on an issue.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/issues/{issue}/issueComments/{issueComment-uid} |
| comment | [string](#string) |  | The text content of the comment. |
| payload | [string](#string) |  | TODO: use struct message instead. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| creator | [string](#string) |  | Format: users/{email} |
| root | [string](#string) | optional | The thread root&#39;s name, set only on replies. Immutable after creation. Format: projects/{project}/issues/{issue}/issueComments/{issueComment} Must name a thread root in the same issue, never a general comment or reply. |
| thread_state | [IssueComment.ThreadState](#bytebase-v1-IssueComment-ThreadState) | optional | Present only on thread roots. Set OPEN on create to start a thread; an anchored root starts one without it. Omit root, thread_state, and statement_anchor to create a general comment. Update through the thread_state field mask to resolve or reopen. Adding a reply does not reopen a resolved thread. |
| statement_anchor | [StatementAnchor](#bytebase-v1-StatementAnchor) |  | Optional source context on a root or reply. A reply&#39;s anchor must share the root&#39;s spec and sheet_sha256 when created; it may narrow the range. Cannot be set on events. Immutable after creation, except that a later review run reporting a review result again moves the result to its statement in the SQL that run reviewed. |
| review_metadata | [IssueComment.ReviewMetadata](#bytebase-v1-IssueComment-ReviewMetadata) |  | Present on review results, the comments the review executor posts. Never accepted on create or update. |
| approval | [IssueComment.Approval](#bytebase-v1-IssueComment-Approval) |  | Approval event. |
| issue_update | [IssueComment.IssueUpdate](#bytebase-v1-IssueComment-IssueUpdate) |  | Issue update event. |
| plan_update | [IssueComment.PlanUpdate](#bytebase-v1-IssueComment-PlanUpdate) |  | Plan update event. |
| review_submission | [IssueComment.ReviewSubmission](#bytebase-v1-IssueComment-ReviewSubmission) |  | Review submission event. |
| review_run_completion | [IssueComment.ReviewRunCompletion](#bytebase-v1-IssueComment-ReviewRunCompletion) |  | Review run completion event. |






<a name="bytebase-v1-IssueComment-Approval"></a>

### IssueComment.Approval
Approval event information.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [IssueComment.Approval.Status](#bytebase-v1-IssueComment-Approval-Status) |  | The approval status. |






<a name="bytebase-v1-IssueComment-IssueUpdate"></a>

### IssueComment.IssueUpdate
Issue update event information.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| from_title | [string](#string) | optional |  |
| to_title | [string](#string) | optional |  |
| from_description | [string](#string) | optional |  |
| to_description | [string](#string) | optional |  |
| from_status | [IssueStatus](#bytebase-v1-IssueStatus) | optional |  |
| to_status | [IssueStatus](#bytebase-v1-IssueStatus) | optional |  |
| from_labels | [string](#string) | repeated |  |
| to_labels | [string](#string) | repeated |  |






<a name="bytebase-v1-IssueComment-PlanUpdate"></a>

### IssueComment.PlanUpdate
Plan update event information (snapshot of plan.config.specs before
and after a PlanService.UpdatePlan call that mutated specs).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| from_specs | [Plan.Spec](#bytebase-v1-Plan-Spec) | repeated |  |
| to_specs | [Plan.Spec](#bytebase-v1-Plan-Spec) | repeated |  |






<a name="bytebase-v1-IssueComment-ReviewMetadata"></a>

### IssueComment.ReviewMetadata
What a review result carries beyond its text.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule_type | [ReviewRuleType](#bytebase-v1-ReviewRuleType) |  | The standard rule judged against. Set on the result of a standard rule, and on no other result. |
| priority | [IssueComment.ReviewMetadata.Priority](#bytebase-v1-IssueComment-ReviewMetadata-Priority) |  |  |
| targets | [string](#string) | repeated | Every database the result applies to, sorted. Format: instances/{instance}/databases/{database} |
| superseded | [bool](#bool) |  | A later run has completed without reporting the result again, whatever its thread state. |
| attempt | [int64](#int64) |  | The ReviewRunCompletion.attempt of the run that posted the result. A result a later run reports again keeps its thread and its attempt. |
| codes | [string](#string) | repeated | The conditions the result of a standard rule reports, as finding codes such as &#34;WT101&#34;, one per reason. A code names the same condition on every engine. Empty on any other result. |
| title | [string](#string) |  | The name of the problem, on one line, for a result that no standard rule names; the comment holds the rest. Empty on the result of a standard rule, which rule_type names. |






<a name="bytebase-v1-IssueComment-ReviewRunCompletion"></a>

### IssueComment.ReviewRunCompletion
A review run completed, and what it did to the earlier results. Posted
by the review, with no creator.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| attempt | [int64](#int64) |  | Identifies the run among the runs on the issue. The results it posted carry the same ReviewMetadata.attempt. |
| posted_count | [int32](#int32) |  | Results the run posted as new threads. |
| kept_count | [int32](#int32) |  | Earlier results the run reported again, which kept their threads. |
| superseded_count | [int32](#int32) |  | Earlier results the run no longer reports, now superseded. |






<a name="bytebase-v1-IssueComment-ReviewSubmission"></a>

### IssueComment.ReviewSubmission
Review submission event information.






<a name="bytebase-v1-ListIssueCommentsRequest"></a>

### ListIssueCommentsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{projects}/issues/{issue} |
| page_size | [int32](#int32) |  | The maximum number of issue comments to return. The service may return fewer than this value. If unspecified, at most 10 issue comments will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListIssueComments` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListIssueComments` must match the call that provided the page token. |
| filter | [string](#string) |  | CEL filter over events, root comments, and replies. Supported: root == null, root == &#34;&lt;comment name&gt;&#34;, or root in [&#34;&lt;comment name&gt;&#34;, ...]. Root names must belong to parent. Empty and root == null return the timeline (events and root comments); other filters return replies only. |






<a name="bytebase-v1-ListIssueCommentsResponse"></a>

### ListIssueCommentsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issue_comments | [IssueComment](#bytebase-v1-IssueComment) | repeated | The issue comments from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-ListIssuesRequest"></a>

### ListIssuesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of issues. Format: projects/{project} |
| page_size | [int32](#int32) |  | The maximum number of issues to return. The service may return fewer than this value. If unspecified, at most 10 issues will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListIssues` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListIssues` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter issues returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - creator: issue creator full name in &#34;users/{email or id}&#34; format, support &#34;==&#34; operator. - status: the issue status, support &#34;==&#34; and &#34;in&#34; operator, check the IssueStatus enum for the values. - create_time: issue create time in &#34;2006-01-02T15:04:05Z07:00&#34; format, support &#34;&gt;=&#34; or &#34;&lt;=&#34; operator. - type: the issue type, support &#34;==&#34; and &#34;in&#34; operator, check the Type enum in the Issue message for the values. - labels: the issue labels, support &#34;==&#34; and &#34;in&#34; operator. - risk_level: the issue risk level, support &#34;in&#34; operator, check the RiskLevel enum for the values. - approval_status: issue approval status, support &#34;==&#34; operator. - current_approver: the issue approver, should in &#34;users/{email} format&#34;, support &#34;==&#34; operator.

For example: creator == &#34;users/ed@bytebase.com&#34; &amp;&amp; status in [&#34;OPEN&#34;, &#34;DONE&#34;] status == &#34;CANCELED&#34; &amp;&amp; type == &#34;DATABASE_CHANGE&#34; labels in [&#34;label1&#34;, &#34;label2&#34;] risk_level in [&#34;HIGH&#34;, &#34;MODERATE&#34;] create_time &gt;= &#34;2025-01-02T15:04:05Z07:00&#34; |
| query | [string](#string) |  | Query is the query statement. |
| order_by | [string](#string) |  | The order by of issues. Support: - create_time - update_time The default sorting order is ascending. For example: - order_by = &#34;create_time desc&#34; - order_by = &#34;update_time asc&#34; |






<a name="bytebase-v1-ListIssuesResponse"></a>

### ListIssuesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issues | [Issue](#bytebase-v1-Issue) | repeated | The issues from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-RejectIssueRequest"></a>

### RejectIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the issue to add a rejection. Format: projects/{project}/issues/{issue} |
| comment | [string](#string) |  | The comment explaining the rejection decision. |






<a name="bytebase-v1-RequestIssueRequest"></a>

### RequestIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the issue to request a issue. Format: projects/{project}/issues/{issue} |
| comment | [string](#string) |  | The comment explaining the request. |






<a name="bytebase-v1-RetryIssueApprovalRequest"></a>

### RetryIssueApprovalRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the issue whose approval-finding should be retried. Format: projects/{project}/issues/{issue} |






<a name="bytebase-v1-ReviewRun"></a>

### ReviewRun



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/issues/{issue}/reviewRun An issue has one review run. The name addresses the current run, which a re-run replaces. |
| state | [ReviewRun.State](#bytebase-v1-ReviewRun-State) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the current run was triggered. Reset on every re-run. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the run reached a terminal state. Unset while RUNNING. |
| error | [google.rpc.Status](#google-rpc-Status) |  | Fatal execution error, set if and only if state is FAILED: the review failed to execute (a platform problem, never the SQL — SQL problems are review results on a SUCCEEDED run). |
| outdated | [bool](#bool) |  | Whether the plan&#39;s SQL changed after this run started, so the run reviews an earlier version of it. The server starts a new run before it creates the rollout automatically. |






<a name="bytebase-v1-RoleGrant"></a>

### RoleGrant



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [string](#string) |  | The requested role. Format: roles/{role}. |
| user | [string](#string) |  | The user to be granted. Format: users/{email}. |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition for the role. Same as the condition in IAM Binding message. |
| expiration | [google.protobuf.Duration](#google-protobuf-Duration) |  | The duration for which the grant is valid. |






<a name="bytebase-v1-RunReviewRequest"></a>

### RunReviewRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/issues/{issue}/reviewRun |






<a name="bytebase-v1-SearchIssuesRequest"></a>

### SearchIssuesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of issues. Format: projects/{project} Use the wildcard &#34;projects/-&#34; to search across collections (AIP-159); the result is restricted to the projects where the caller holds bb.issues.get. For a concrete project, the caller must hold bb.issues.get on that project or the request is denied. |
| page_size | [int32](#int32) |  | The maximum number of issues to return. The service may return fewer than this value. If unspecified, at most 10 issues will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `SearchIssues` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `SearchIssues` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter issues returned in the list. Check the filter field in the ListIssuesRequest message. |
| query | [string](#string) |  | Query is the query statement. |
| order_by | [string](#string) |  | The order by of issues. Support: - create_time - update_time The default sorting order is ascending. For example: - order_by = &#34;create_time desc&#34; - order_by = &#34;update_time asc&#34; |






<a name="bytebase-v1-SearchIssuesResponse"></a>

### SearchIssuesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issues | [Issue](#bytebase-v1-Issue) | repeated | The issues from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-StatementAnchor"></a>

### StatementAnchor
The saved statement revision and range referenced by a comment.
Source currency is derived by comparing the spec and hash with the current plan.
Historical SQL is available through SheetService.GetSheet with this hash.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec | [string](#string) |  | The Plan.Spec.id in the issue&#39;s plan; may no longer resolve after deletion. |
| sheet_sha256 | [string](#string) |  | SHA256 of the saved sheet, as 64 lowercase hexadecimal characters. |
| start_position | [Position](#bytebase-v1-Position) |  | One-based lines and Unicode code-point columns. When both columns are zero, the range covers whole lines, including the end line. Otherwise both columns must be positive, start_position is inclusive, and end_position is exclusive. |
| end_position | [Position](#bytebase-v1-Position) |  |  |






<a name="bytebase-v1-UpdateIssueCommentRequest"></a>

### UpdateIssueCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The issue name Format: projects/{project}/issues/{issue} |
| issue_comment | [IssueComment](#bytebase-v1-IssueComment) |  | The comment to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the issue comment is not found, a new issue comment will be created. In this situation, `update_mask` is ignored. |






<a name="bytebase-v1-UpdateIssueRequest"></a>

### UpdateIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issue | [Issue](#bytebase-v1-Issue) |  | The issue to update.

The issue&#39;s `name` field is used to identify the issue to update. Format: projects/{project}/issues/{issue} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the issue is not found, a new issue will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-Issue-Approver-Status"></a>

### Issue.Approver.Status
The approval status of an approver.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 | Unspecified status. |
| PENDING | 1 | Awaiting approval. |
| APPROVED | 2 | Approved. |
| REJECTED | 3 | Rejected. |



<a name="bytebase-v1-Issue-Type"></a>

### Issue.Type
The type of issue.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified issue type. |
| DATABASE_CHANGE | 1 | Database schema or data change. |
| ROLE_GRANT | 2 | Role grant request. |
| ACCESS_GRANT | 4 | Temporary access grant request. |



<a name="bytebase-v1-IssueComment-Approval-Status"></a>

### IssueComment.Approval.Status
Approval status values.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 | Unspecified status. |
| PENDING | 1 | Approval pending. |
| APPROVED | 2 | Approved. |
| REJECTED | 3 | Rejected. |



<a name="bytebase-v1-IssueComment-ReviewMetadata-Priority"></a>

### IssueComment.ReviewMetadata.Priority
Priority says what resolving the thread means. It has no bearing on
blocking, which thread_state alone decides.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PRIORITY_UNSPECIFIED | 0 |  |
| P0 | 1 | The SQL is wrong and must change. |
| P1 | 2 | Dangerous but legitimate; a person must accept it. |
| P2 | 3 | Advisory. |



<a name="bytebase-v1-IssueComment-ThreadState"></a>

### IssueComment.ThreadState


| Name | Number | Description |
| ---- | ------ | ----------- |
| THREAD_STATE_UNSPECIFIED | 0 |  |
| OPEN | 1 |  |
| RESOLVED | 2 |  |



<a name="bytebase-v1-ReviewRun-State"></a>

### ReviewRun.State
There is no canceled state: a run has no effect until its fenced
completion transaction, so a re-run supersedes it instead.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATE_UNSPECIFIED | 0 |  |
| RUNNING | 1 | Queued or running. |
| SUCCEEDED | 2 | Every (spec, target) unit in scope was evaluated. SUCCEEDED does not mean the review passed: whether problems remain is judged from open comments. |
| FAILED | 3 | At least one unit was not evaluated; the cause is in `error`. |


 

 


<a name="bytebase-v1-IssueService"></a>

### IssueService
IssueService manages issues for tracking database changes and tasks.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetIssue | [GetIssueRequest](#bytebase-v1-GetIssueRequest) | [Issue](#bytebase-v1-Issue) | Retrieves an issue by name. Permissions required: bb.issues.get |
| CreateIssue | [CreateIssueRequest](#bytebase-v1-CreateIssueRequest) | [Issue](#bytebase-v1-Issue) | Creates a new issue for database changes or tasks. Permissions required: bb.issues.create |
| ListIssues | [ListIssuesRequest](#bytebase-v1-ListIssuesRequest) | [ListIssuesResponse](#bytebase-v1-ListIssuesResponse) | Lists issues in a project. Permissions required: bb.issues.list |
| SearchIssues | [SearchIssuesRequest](#bytebase-v1-SearchIssuesRequest) | [SearchIssuesResponse](#bytebase-v1-SearchIssuesResponse) | Search for issues that the caller has the bb.issues.get permission on and also satisfy the specified filter &amp; query. Permissions required: bb.issues.get |
| UpdateIssue | [UpdateIssueRequest](#bytebase-v1-UpdateIssueRequest) | [Issue](#bytebase-v1-Issue) | Updates an issue&#39;s properties such as title, description, or labels. Permissions required: bb.issues.update |
| ListIssueComments | [ListIssueCommentsRequest](#bytebase-v1-ListIssueCommentsRequest) | [ListIssueCommentsResponse](#bytebase-v1-ListIssueCommentsResponse) | Lists comments on an issue. Permissions required: bb.issueComments.list |
| GetIssueComment | [GetIssueCommentRequest](#bytebase-v1-GetIssueCommentRequest) | [IssueComment](#bytebase-v1-IssueComment) | Gets a comment on an issue: an event, a root comment or a reply. The web address of a comment is its plan&#39;s page followed by #issueComments/{issueComment}; the plan&#39;s issue field and that fragment, joined by a slash, are the comment&#39;s name. Permissions required: bb.issueComments.list |
| CreateIssueComment | [CreateIssueCommentRequest](#bytebase-v1-CreateIssueCommentRequest) | [IssueComment](#bytebase-v1-IssueComment) | Adds a comment to an issue. Permissions required: bb.issueComments.create |
| UpdateIssueComment | [UpdateIssueCommentRequest](#bytebase-v1-UpdateIssueCommentRequest) | [IssueComment](#bytebase-v1-IssueComment) | Updates an existing issue comment. Permissions required: bb.issueComments.update |
| BatchUpdateIssuesStatus | [BatchUpdateIssuesStatusRequest](#bytebase-v1-BatchUpdateIssuesStatusRequest) | [BatchUpdateIssuesStatusResponse](#bytebase-v1-BatchUpdateIssuesStatusResponse) | Updates the status of multiple issues in a single operation. Permissions required: bb.issues.update |
| ApproveIssue | [ApproveIssueRequest](#bytebase-v1-ApproveIssueRequest) | [Issue](#bytebase-v1-Issue) | Approves an issue. Access determined by approval flow configuration - caller must be a designated approver for the current approval step. Permissions required: None (determined by approval flow) |
| RejectIssue | [RejectIssueRequest](#bytebase-v1-RejectIssueRequest) | [Issue](#bytebase-v1-Issue) | Rejects an issue. Access determined by approval flow configuration - caller must be a designated approver for the current approval step. Permissions required: None (determined by approval flow) |
| RequestIssue | [RequestIssueRequest](#bytebase-v1-RequestIssueRequest) | [Issue](#bytebase-v1-Issue) | Requests changes on an issue. Access determined by approval flow configuration - caller must be a designated approver for the current approval step. Permissions required: None (determined by approval flow) |
| RetryIssueApproval | [RetryIssueApprovalRequest](#bytebase-v1-RetryIssueApprovalRequest) | [Issue](#bytebase-v1-Issue) | Re-runs approval-template finding for an issue stuck in CHECKING. Useful when the synchronous post-create finding errored (e.g. against a malformed workspace approval rule) and the operator has since corrected it — without this, the issue would remain in CHECKING indefinitely because there is no other retry path for non-DATABASE_CHANGE issue types. Idempotent: returns the existing issue unchanged when approval-finding has already completed. Permissions required: None (caller must be the issue creator; mirrors RequestIssue&#39;s authorization model). |
| GetReviewRun | [GetReviewRunRequest](#bytebase-v1-GetReviewRunRequest) | [ReviewRun](#bytebase-v1-ReviewRun) | Gets the review run of an issue. The run carries the execution state only; review results are issue comments. An issue the review has never run on is NOT_FOUND. Permissions required: bb.reviewRuns.get |
| RunReview | [RunReviewRequest](#bytebase-v1-RunReviewRequest) | [ReviewRun](#bytebase-v1-ReviewRun) | Starts the review of an issue. It replaces the current run unconditionally: an execution in flight is superseded (its completion is fenced off), and the returned run is RUNNING. Review results are not returned by this RPC: they are posted as issue comments. The returned run carries the execution state only, and GetReviewRun reads it back. The audit log is the only record of who triggered a run. Permissions required: bb.reviewRuns.run |

 



<a name="v1_setting_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/setting_service.proto



<a name="bytebase-v1-AISetting"></a>

### AISetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enabled | [bool](#bool) |  |  |
| provider | [AISetting.Provider](#bytebase-v1-AISetting-Provider) |  |  |
| endpoint | [string](#string) |  |  |
| api_key | [string](#string) |  |  |
| model | [string](#string) |  |  |
| version | [string](#string) |  |  |
| sql_review_enabled | [bool](#bool) |  | Whether the AI SQL review may run. It is off by default and is a consent of its own beside `enabled`: a review sends the statements of a change to the provider, and can send the schema of its target databases and their table statistics. |






<a name="bytebase-v1-Algorithm"></a>

### Algorithm



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| full_mask | [Algorithm.FullMask](#bytebase-v1-Algorithm-FullMask) |  |  |
| range_mask | [Algorithm.RangeMask](#bytebase-v1-Algorithm-RangeMask) |  |  |
| md5_mask | [Algorithm.MD5Mask](#bytebase-v1-Algorithm-MD5Mask) |  |  |
| inner_outer_mask | [Algorithm.InnerOuterMask](#bytebase-v1-Algorithm-InnerOuterMask) |  |  |
| sha256_mask | [Algorithm.SHA256Mask](#bytebase-v1-Algorithm-SHA256Mask) |  |  |






<a name="bytebase-v1-Algorithm-FullMask"></a>

### Algorithm.FullMask



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| substitution | [string](#string) |  | substitution is the string used to replace the original value, the max length of the string is 16 bytes. |






<a name="bytebase-v1-Algorithm-InnerOuterMask"></a>

### Algorithm.InnerOuterMask



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| prefix_len | [int32](#int32) |  |  |
| suffix_len | [int32](#int32) |  |  |
| type | [Algorithm.InnerOuterMask.MaskType](#bytebase-v1-Algorithm-InnerOuterMask-MaskType) |  |  |
| substitution | [string](#string) |  | substitution is the string used to replace the masked portion, the max length of the string is 16 bytes. |






<a name="bytebase-v1-Algorithm-MD5Mask"></a>

### Algorithm.MD5Mask
Deprecated for new rules; retained for backward compatibility.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| salt | [string](#string) |  | salt is the salt value to generate a different hash that with the word alone. |






<a name="bytebase-v1-Algorithm-RangeMask"></a>

### Algorithm.RangeMask



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| slices | [Algorithm.RangeMask.Slice](#bytebase-v1-Algorithm-RangeMask-Slice) | repeated | We store it as a repeated field to face the fact that the original value may have multiple parts should be masked. But frontend can be started with a single rule easily. |






<a name="bytebase-v1-Algorithm-RangeMask-Slice"></a>

### Algorithm.RangeMask.Slice



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start | [int32](#int32) |  | start is the start character index (0-based) of the original value, should be less than end. Uses character indices (not byte offsets) for display-oriented masking. Example: For &#34;你好world&#34;, character index 2 refers to &#39;w&#39; (the 3rd character). |
| end | [int32](#int32) |  | end is the end character index (exclusive) of the original value. Uses character indices (not byte offsets) for display-oriented masking. |
| substitution | [string](#string) |  | substitution is the string used to replace the OriginalValue[start:end). |






<a name="bytebase-v1-Algorithm-SHA256Mask"></a>

### Algorithm.SHA256Mask
Replaces values with their lowercase hex-encoded SHA-256 digest using a
cryptographically random salt generated once per query execution.






<a name="bytebase-v1-Announcement"></a>

### Announcement



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| text | [string](#string) |  | The text of announcement |
| link | [string](#string) |  | The optional link, user can follow the link to check extra details |
| theme | [Announcement.AnnouncementTheme](#bytebase-v1-Announcement-AnnouncementTheme) |  | Banner colors. Built-in presets (info/warning/critical) are a frontend-only concept that seeds these colors; the store only holds them. |






<a name="bytebase-v1-Announcement-AnnouncementTheme"></a>

### Announcement.AnnouncementTheme



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| background | [google.type.Color](#google-type-Color) |  |  |
| text | [google.type.Color](#google-type-Color) |  |  |






<a name="bytebase-v1-AppIMSetting"></a>

### AppIMSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| settings | [AppIMSetting.IMSetting](#bytebase-v1-AppIMSetting-IMSetting) | repeated |  |






<a name="bytebase-v1-AppIMSetting-DingTalk"></a>

### AppIMSetting.DingTalk



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| client_id | [string](#string) |  |  |
| client_secret | [string](#string) |  |  |
| robot_code | [string](#string) |  |  |






<a name="bytebase-v1-AppIMSetting-Feishu"></a>

### AppIMSetting.Feishu



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| app_id | [string](#string) |  |  |
| app_secret | [string](#string) |  |  |






<a name="bytebase-v1-AppIMSetting-IMSetting"></a>

### AppIMSetting.IMSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [WebhookType](#bytebase-v1-WebhookType) |  |  |
| slack | [AppIMSetting.Slack](#bytebase-v1-AppIMSetting-Slack) |  |  |
| feishu | [AppIMSetting.Feishu](#bytebase-v1-AppIMSetting-Feishu) |  |  |
| wecom | [AppIMSetting.Wecom](#bytebase-v1-AppIMSetting-Wecom) |  |  |
| lark | [AppIMSetting.Lark](#bytebase-v1-AppIMSetting-Lark) |  |  |
| dingtalk | [AppIMSetting.DingTalk](#bytebase-v1-AppIMSetting-DingTalk) |  |  |
| teams | [AppIMSetting.Teams](#bytebase-v1-AppIMSetting-Teams) |  |  |






<a name="bytebase-v1-AppIMSetting-Lark"></a>

### AppIMSetting.Lark



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| app_id | [string](#string) |  |  |
| app_secret | [string](#string) |  |  |






<a name="bytebase-v1-AppIMSetting-Slack"></a>

### AppIMSetting.Slack



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  |  |






<a name="bytebase-v1-AppIMSetting-Teams"></a>

### AppIMSetting.Teams



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tenant_id | [string](#string) |  | Azure AD tenant ID (Directory ID). |
| client_id | [string](#string) |  | Azure AD application (client) ID. |
| client_secret | [string](#string) |  | Azure AD client secret. |






<a name="bytebase-v1-AppIMSetting-Wecom"></a>

### AppIMSetting.Wecom



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| corp_id | [string](#string) |  |  |
| agent_id | [string](#string) |  |  |
| secret | [string](#string) |  |  |






<a name="bytebase-v1-DataClassificationSetting"></a>

### DataClassificationSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| configs | [DataClassificationSetting.DataClassificationConfig](#bytebase-v1-DataClassificationSetting-DataClassificationConfig) | repeated |  |






<a name="bytebase-v1-DataClassificationSetting-DataClassificationConfig"></a>

### DataClassificationSetting.DataClassificationConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | id is the uuid for classification. Each project can chose one classification config. |
| title | [string](#string) |  |  |
| levels | [DataClassificationSetting.DataClassificationConfig.Level](#bytebase-v1-DataClassificationSetting-DataClassificationConfig-Level) | repeated | levels is user defined level list for classification. |
| classification | [DataClassificationSetting.DataClassificationConfig.ClassificationEntry](#bytebase-v1-DataClassificationSetting-DataClassificationConfig-ClassificationEntry) | repeated | classification is the id - DataClassification map. The id should in [0-9]&#43;-[0-9]&#43;-[0-9]&#43; format. |






<a name="bytebase-v1-DataClassificationSetting-DataClassificationConfig-ClassificationEntry"></a>

### DataClassificationSetting.DataClassificationConfig.ClassificationEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [DataClassificationSetting.DataClassificationConfig.DataClassification](#bytebase-v1-DataClassificationSetting-DataClassificationConfig-DataClassification) |  |  |






<a name="bytebase-v1-DataClassificationSetting-DataClassificationConfig-DataClassification"></a>

### DataClassificationSetting.DataClassificationConfig.DataClassification



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | id is the classification id in [0-9]&#43;-[0-9]&#43;-[0-9]&#43; format. |
| title | [string](#string) |  |  |
| level | [int32](#int32) | optional | The sensitivity level. Maps to Level.level. |






<a name="bytebase-v1-DataClassificationSetting-DataClassificationConfig-Level"></a>

### DataClassificationSetting.DataClassificationConfig.Level



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  |  |
| level | [int32](#int32) |  | The numeric level for ordering. Higher = more sensitive. |






<a name="bytebase-v1-EmailSetting"></a>

### EmailSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| from | [string](#string) |  |  |
| from_name | [string](#string) |  |  |
| type | [EmailSetting.Type](#bytebase-v1-EmailSetting-Type) |  |  |
| smtp | [EmailSetting.SMTPConfig](#bytebase-v1-EmailSetting-SMTPConfig) |  |  |






<a name="bytebase-v1-EmailSetting-SMTPConfig"></a>

### EmailSetting.SMTPConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| host | [string](#string) |  |  |
| port | [int32](#int32) |  |  |
| username | [string](#string) |  |  |
| password | [string](#string) |  |  |
| encryption | [EmailSetting.SMTPConfig.Encryption](#bytebase-v1-EmailSetting-SMTPConfig-Encryption) |  |  |
| authentication | [EmailSetting.SMTPConfig.Authentication](#bytebase-v1-EmailSetting-SMTPConfig-Authentication) |  |  |






<a name="bytebase-v1-EnvironmentSetting"></a>

### EnvironmentSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| environments | [EnvironmentSetting.Environment](#bytebase-v1-EnvironmentSetting-Environment) | repeated |  |






<a name="bytebase-v1-EnvironmentSetting-Environment"></a>

### EnvironmentSetting.Environment



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the environment. Format: environments/{environment}. Output only. |
| id | [string](#string) |  | The resource id of the environment. This value should be 4-63 characters, and valid characters are /[a-z][0-9]-/. |
| title | [string](#string) |  | The display name of the environment. |
| tags | [EnvironmentSetting.Environment.TagsEntry](#bytebase-v1-EnvironmentSetting-Environment-TagsEntry) | repeated |  |
| color | [google.type.Color](#google-type-Color) |  |  |






<a name="bytebase-v1-EnvironmentSetting-Environment-TagsEntry"></a>

### EnvironmentSetting.Environment.TagsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-ExportSetting"></a>

### ExportSetting
ExportSetting holds each export destination provider&#39;s credentials.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sharepoint | [SharePointSetting](#bytebase-v1-SharePointSetting) |  | Unset when SharePoint is not configured. |






<a name="bytebase-v1-GetSettingRequest"></a>

### GetSettingRequest
The request message for getting a setting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the setting. |






<a name="bytebase-v1-GetSettingResponse"></a>

### GetSettingResponse
The response message for getting a setting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| setting | [Setting](#bytebase-v1-Setting) |  |  |






<a name="bytebase-v1-ListSettingsRequest"></a>

### ListSettingsRequest







<a name="bytebase-v1-ListSettingsResponse"></a>

### ListSettingsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| settings | [Setting](#bytebase-v1-Setting) | repeated | The settings from the specified request. |






<a name="bytebase-v1-MCPSetting"></a>

### MCPSetting
MCPSetting is what an MCP (Model Context Protocol) session may do in this
workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| capability | [MCPSetting.Capability](#bytebase-v1-MCPSetting-Capability) |  | The maximum capability available to MCP sessions in this workspace, acting as an admin-set ceiling. Enforced server-side at three points: the /mcp endpoint decides whether a connection is admitted at all, the ceiling gate on the internal MCP chain decides, per request, which method classes are served, and under READ_ONLY the SQL clamp decides, per statement, whether it only reads. |
| project_scope | [MCPSetting.ProjectScope](#bytebase-v1-MCPSetting-ProjectScope) |  | Read as ALL_PROJECTS or SELECTED_PROJECTS, never PROJECT_SCOPE_UNSPECIFIED. Writing PROJECT_SCOPE_UNSPECIFIED is rejected. |
| allowed_projects | [string](#string) | repeated | The projects MCP may reach under SELECTED_PROJECTS. Format: projects/{project} Saving SELECTED_PROJECTS needs at least one, and every project added must be active. Must be empty under ALL_PROJECTS. Actuator info leaves it out. |






<a name="bytebase-v1-SQLEditorThemeSetting"></a>

### SQLEditorThemeSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| monaco_base | [string](#string) |  |  |
| tokens | [SQLEditorThemeSetting.TokensEntry](#bytebase-v1-SQLEditorThemeSetting-TokensEntry) | repeated | CSS token colors. |






<a name="bytebase-v1-SQLEditorThemeSetting-TokensEntry"></a>

### SQLEditorThemeSetting.TokensEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [google.type.Color](#google-type-Color) |  |  |






<a name="bytebase-v1-SemanticTypeSetting"></a>

### SemanticTypeSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| types | [SemanticTypeSetting.SemanticType](#bytebase-v1-SemanticTypeSetting-SemanticType) | repeated |  |






<a name="bytebase-v1-SemanticTypeSetting-SemanticType"></a>

### SemanticTypeSetting.SemanticType



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | id is the uuid for semantic type. |
| title | [string](#string) |  | the title of the semantic type, it should not be empty. |
| description | [string](#string) |  | the description of the semantic type, it can be empty. |
| algorithm | [Algorithm](#bytebase-v1-Algorithm) |  | Deprecated for new semantic types: configure masking algorithms on MaskingRulePolicy instead. Retained as an optional fallback for backward compatibility. |
| icon | [string](#string) |  | icon is the icon for semantic type, it can be emoji or base64 encoded image. |






<a name="bytebase-v1-Setting"></a>

### Setting
The schema of setting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the setting. Format: settings/{setting} Example: &#34;settings/SEMANTIC_TYPES&#34; |
| value | [SettingValue](#bytebase-v1-SettingValue) |  | The configuration value of the setting. |






<a name="bytebase-v1-SettingValue"></a>

### SettingValue
The data in setting value.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| app_im | [AppIMSetting](#bytebase-v1-AppIMSetting) |  |  |
| workspace_profile | [WorkspaceProfileSetting](#bytebase-v1-WorkspaceProfileSetting) |  |  |
| workspace_approval | [WorkspaceApprovalSetting](#bytebase-v1-WorkspaceApprovalSetting) |  |  |
| data_classification | [DataClassificationSetting](#bytebase-v1-DataClassificationSetting) |  |  |
| semantic_type | [SemanticTypeSetting](#bytebase-v1-SemanticTypeSetting) |  |  |
| ai | [AISetting](#bytebase-v1-AISetting) |  |  |
| environment | [EnvironmentSetting](#bytebase-v1-EnvironmentSetting) |  |  |
| email | [EmailSetting](#bytebase-v1-EmailSetting) |  |  |
| mcp | [MCPSetting](#bytebase-v1-MCPSetting) |  |  |
| export | [ExportSetting](#bytebase-v1-ExportSetting) |  |  |






<a name="bytebase-v1-SharePointSetting"></a>

### SharePointSetting
SharePointSetting is the Microsoft Entra application that uploads exports to
SharePoint. It is granted access per library by the customer&#39;s SharePoint
administrators.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tenant_id | [string](#string) |  | The Microsoft Entra tenant (directory) ID. |
| client_id | [string](#string) |  | The application (client) ID. |
| client_secret | [string](#string) |  | The client secret. It is never returned. |
| client_secret_set | [bool](#bool) |  | Whether a client secret is stored. |






<a name="bytebase-v1-TestEmailSettingRequest"></a>

### TestEmailSettingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  |  |
| email_setting | [EmailSetting](#bytebase-v1-EmailSetting) |  |  |
| to | [string](#string) |  |  |






<a name="bytebase-v1-TestEmailSettingResponse"></a>

### TestEmailSettingResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| success | [bool](#bool) |  |  |
| error | [string](#string) |  |  |






<a name="bytebase-v1-UpdateSettingRequest"></a>

### UpdateSettingRequest
The request message for updating or creating a setting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| setting | [Setting](#bytebase-v1-Setting) |  | The setting to update. |
| validate_only | [bool](#bool) |  | validate_only is a flag to indicate whether to validate the setting value, server would not persist the setting value if it is true. |
| allow_missing | [bool](#bool) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |






<a name="bytebase-v1-WorkspaceApprovalSetting"></a>

### WorkspaceApprovalSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rules | [WorkspaceApprovalSetting.Rule](#bytebase-v1-WorkspaceApprovalSetting-Rule) | repeated |  |






<a name="bytebase-v1-WorkspaceApprovalSetting-Rule"></a>

### WorkspaceApprovalSetting.Rule



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [ApprovalTemplate](#bytebase-v1-ApprovalTemplate) |  |  |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition that is associated with the rule. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

The `source` field filters which rules apply. The `condition` field then evaluates with full context.

All supported variables: statement.affected_rows: affected row count in the DDL/DML, support &#34;==&#34;, &#34;!=&#34;, &#34;&lt;&#34;, &#34;&lt;=&#34;, &#34;&gt;&#34;, &#34;&gt;=&#34; operations. statement.table_rows: table row count number, support &#34;==&#34;, &#34;!=&#34;, &#34;&lt;&#34;, &#34;&lt;=&#34;, &#34;&gt;&#34;, &#34;&gt;=&#34; operations. resource.environment_id: the environment resource id, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operations. resource.project_id: the project resource id, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34;, &#34;contains()&#34;, &#34;matches()&#34;, &#34;startsWith()&#34;, &#34;endsWith()&#34; operations. resource.db_engine: the database engine type, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operations. Check the Engine enum for values. statement.sql_type: the SQL type, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operations. resource.database_name: the database name, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34;, &#34;contains()&#34;, &#34;matches()&#34;, &#34;startsWith()&#34;, &#34;endsWith()&#34; operations. resource.schema_name: the schema name, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34;, &#34;contains()&#34;, &#34;matches()&#34;, &#34;startsWith()&#34;, &#34;endsWith()&#34; operations. resource.table_name: the table name, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34;, &#34;contains()&#34;, &#34;matches()&#34;, &#34;startsWith()&#34;, &#34;endsWith()&#34; operations. statement.text: the SQL statement, support &#34;contains()&#34;, &#34;matches()&#34;, &#34;startsWith()&#34;, &#34;endsWith()&#34; operations. request.expiration_days: the role expiration days for the request, support &#34;==&#34;, &#34;!=&#34;, &#34;&lt;&#34;, &#34;&lt;=&#34;, &#34;&gt;&#34;, &#34;&gt;=&#34; operations. request.role: the request role full name, support &#34;==&#34;, &#34;!=&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34;, &#34;contains()&#34;, &#34;matches()&#34;, &#34;startsWith()&#34;, &#34;endsWith()&#34; operations.

When source is CHANGE_DATABASE, support: statement.*, resource.* (excluding request.*) When source is CREATE_DATABASE, support: resource.environment_id, resource.project_id, resource.db_engine, resource.database_name When source is REQUEST_ROLE, support: resource.project_id, request.expiration_days, request.role When source is REQUEST_ACCESS, support: resource.environment_id, resource.project_id, resource.db_engine, resource.database_name, resource.schema_name, resource.table_name, request.unmask, request.data_export

For examples: resource.environment_id == &#34;prod&#34; &amp;&amp; statement.affected_rows &gt;= 100 resource.table_name.matches(&#34;sensitive_.*&#34;) &amp;&amp; resource.db_engine == &#34;MYSQL&#34; |
| source | [WorkspaceApprovalSetting.Rule.Source](#bytebase-v1-WorkspaceApprovalSetting-Rule-Source) |  |  |






<a name="bytebase-v1-WorkspaceProfileSetting"></a>

### WorkspaceProfileSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| external_url | [string](#string) |  | The external URL is used for sso authentication callback. |
| disallow_signup | [bool](#bool) |  | Disallow self-service signup, users can only be invited by the owner. |
| require_mfa | [bool](#bool) |  | Require MFA for all users. |
| refresh_token_duration | [google.protobuf.Duration](#google-protobuf-Duration) |  | The duration for refresh token. Default is 7 days. |
| announcement | [Announcement](#bytebase-v1-Announcement) |  | The setting of custom announcement |
| maximum_request_expiration | [google.protobuf.Duration](#google-protobuf-Duration) |  | The max expiration duration for data access requests. 0 means no limit. Negative values are rejected. |
| domains | [string](#string) | repeated | The workspace domain, e.g., bytebase.com. |
| enforce_identity_domain | [bool](#bool) |  | Only user and group from the domains can be created and login. |
| database_change_mode | [DatabaseChangeMode](#bytebase-v1-DatabaseChangeMode) |  | The workspace database change mode. |
| disallow_password_signin | [bool](#bool) |  | Whether password sign-in is disabled for all end users. |
| enable_metric_collection | [bool](#bool) |  | Whether to enable metric collection for the workspace. |
| inactive_session_timeout | [google.protobuf.Duration](#google-protobuf-Duration) |  | The session expiration time if not activity detected for the user. 0 means no limit. Otherwise at least 15 minutes. |
| enable_audit_log_stdout | [bool](#bool) |  | Whether to enable audit logging to stdout in structured JSON format. Requires TEAM or ENTERPRISE license. |
| watermark | [bool](#bool) |  | Whether to display watermark on pages. Requires ENTERPRISE license. |
| password_restriction | [WorkspaceProfileSetting.PasswordRestriction](#bytebase-v1-WorkspaceProfileSetting-PasswordRestriction) |  | Password restriction settings. |
| access_token_duration | [google.protobuf.Duration](#google-protobuf-Duration) |  | **Deprecated.** Deprecated: access tokens always last 1 hour, and the server ignores this field. |
| enable_debug | [bool](#bool) |  | Whether debug mode is enabled. |
| sql_result_size | [int64](#int64) |  | The maximum result size limit in bytes for query and export, works for the SQL Editor and Export Center. The default value is 100MB, we will use the default value if the setting not exists, or the limit is 0. Negative values are rejected. It cannot be changed on Bytebase Cloud, which ignores it and always uses the default. |
| query_timeout | [google.protobuf.Duration](#google-protobuf-Duration) |  | The query timeout duration for query and export, works for the SQL Editor and Export Center. |
| allow_email_code_signin | [bool](#bool) |  | Allow signin/signup using email &#43; a 6-digit one-time verification code. Requires the EMAIL setting to be configured on the workspace. |
| sql_editor_theme_id | [string](#string) |  | Enforced SQL Editor theme id: OPAQUE — a frontend-resolved built-in preset id OR a custom theme&#39;s uuid. Empty ⇒ default light. |
| sql_editor_custom_theme | [SQLEditorThemeSetting](#bytebase-v1-SQLEditorThemeSetting) |  | The enforced CUSTOM theme&#39;s full definition — present ONLY when sql_editor_theme_id is a custom uuid. tokens is always complete. |
| maximum_role_expiration | [google.protobuf.Duration](#google-protobuf-Duration) |  | The max expiration duration for request role. 0 means no limit. Negative values are rejected. Deprecated: use just-in-time access request flows instead. |
| directory_sync_token_configured | [bool](#bool) |  | Whether a directory sync token has been generated for this workspace. The token itself is never returned; this only lets the UI decide between offering &#34;generate&#34; and &#34;regenerate&#34;. |
| task_run_log_retention_days | [int32](#int32) |  | The number of days to keep the executed statements in the logs of finished task runs. Older ones are deleted permanently, including those logged before this was set. 0 keeps them forever. It cannot be changed on Bytebase Cloud, which ignores it and keeps them for 90 days. |






<a name="bytebase-v1-WorkspaceProfileSetting-PasswordRestriction"></a>

### WorkspaceProfileSetting.PasswordRestriction



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| min_length | [int32](#int32) |  | min_length is the minimum password length. It must be at least 8. |
| require_number | [bool](#bool) |  | require_number requires the password to contain at least one number. |
| require_letter | [bool](#bool) |  | require_letter requires the password to contain at least one letter, either uppercase or lowercase. |
| require_uppercase_letter | [bool](#bool) |  | require_uppercase_letter requires the password to contain at least one uppercase letter. |
| require_special_character | [bool](#bool) |  | require_special_character requires the password to contain at least one special character. |
| require_reset_password_for_first_login | [bool](#bool) |  | require_reset_password_for_first_login requires users to change their password after their first login. |
| password_rotation | [google.protobuf.Duration](#google-protobuf-Duration) |  | password_rotation requires users to change their password after the duration. |





 


<a name="bytebase-v1-AISetting-Provider"></a>

### AISetting.Provider


| Name | Number | Description |
| ---- | ------ | ----------- |
| PROVIDER_UNSPECIFIED | 0 |  |
| OPEN_AI | 1 |  |
| CLAUDE | 2 |  |
| GEMINI | 3 |  |
| AZURE_OPENAI | 4 |  |



<a name="bytebase-v1-Algorithm-InnerOuterMask-MaskType"></a>

### Algorithm.InnerOuterMask.MaskType


| Name | Number | Description |
| ---- | ------ | ----------- |
| MASK_TYPE_UNSPECIFIED | 0 |  |
| INNER | 1 |  |
| OUTER | 2 |  |



<a name="bytebase-v1-DatabaseChangeMode"></a>

### DatabaseChangeMode


| Name | Number | Description |
| ---- | ------ | ----------- |
| DATABASE_CHANGE_MODE_UNSPECIFIED | 0 |  |
| PIPELINE | 1 | A more advanced database change process, including custom approval workflows and other advanced features. Default to this mode. |
| EDITOR | 2 | A simple database change process in SQL editor. Users can execute SQL directly. |



<a name="bytebase-v1-EmailSetting-SMTPConfig-Authentication"></a>

### EmailSetting.SMTPConfig.Authentication


| Name | Number | Description |
| ---- | ------ | ----------- |
| AUTHENTICATION_UNSPECIFIED | 0 |  |
| AUTHENTICATION_NONE | 1 |  |
| PLAIN | 2 |  |
| LOGIN | 3 |  |
| CRAM_MD5 | 4 |  |



<a name="bytebase-v1-EmailSetting-SMTPConfig-Encryption"></a>

### EmailSetting.SMTPConfig.Encryption


| Name | Number | Description |
| ---- | ------ | ----------- |
| ENCRYPTION_UNSPECIFIED | 0 |  |
| ENCRYPTION_NONE | 1 |  |
| STARTTLS | 2 |  |
| SSL_TLS | 3 |  |



<a name="bytebase-v1-EmailSetting-Type"></a>

### EmailSetting.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| SMTP | 1 |  |



<a name="bytebase-v1-MCPSetting-Capability"></a>

### MCPSetting.Capability
Capability is the ceiling: a session runs at this level or lower.
Writing CAPABILITY_UNSPECIFIED, explicitly or by leaving
value.mcp.capability out of the update mask, is rejected.

| Name | Number | Description |
| ---- | ------ | ----------- |
| CAPABILITY_UNSPECIFIED | 0 |  |
| DISABLED | 1 | MCP connections are rejected. |
| READ_ONLY | 3 | MCP may inspect metadata and run read-only queries. A session opens, and what it may do is decided per method by the capability gate and per statement by the SQL clamp: a request holding a statement that is not a read is refused whole, and where the engine&#39;s driver has one the database session is opened read-only as well. |
| READ_WRITE | 4 | MCP may perform mutations, still bounded by the user&#39;s RBAC. |



<a name="bytebase-v1-MCPSetting-ProjectScope"></a>

### MCPSetting.ProjectScope
Which projects MCP may reach.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PROJECT_SCOPE_UNSPECIFIED | 0 |  |
| ALL_PROJECTS | 1 | Every project, including projects created later. |
| SELECTED_PROJECTS | 2 | Only the projects in allowed_projects. A project created later is excluded until an admin adds it. |



<a name="bytebase-v1-Setting-SettingName"></a>

### Setting.SettingName


| Name | Number | Description |
| ---- | ------ | ----------- |
| SETTING_NAME_UNSPECIFIED | 0 |  |
| WORKSPACE_PROFILE | 1 |  |
| WORKSPACE_APPROVAL | 2 |  |
| APP_IM | 3 |  |
| AI | 4 |  |
| DATA_CLASSIFICATION | 5 |  |
| SEMANTIC_TYPES | 6 |  |
| ENVIRONMENT | 7 |  |
| EMAIL | 8 |  |
| MCP | 9 |  |
| EXPORT | 10 |  |



<a name="bytebase-v1-WorkspaceApprovalSetting-Rule-Source"></a>

### WorkspaceApprovalSetting.Rule.Source


| Name | Number | Description |
| ---- | ------ | ----------- |
| SOURCE_UNSPECIFIED | 0 |  |
| CHANGE_DATABASE | 1 |  |
| CREATE_DATABASE | 2 |  |
| REQUEST_ROLE | 4 |  |
| REQUEST_ACCESS | 5 |  |


 

 


<a name="bytebase-v1-SettingService"></a>

### SettingService
SettingService manages workspace-level settings and configurations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListSettings | [ListSettingsRequest](#bytebase-v1-ListSettingsRequest) | [ListSettingsResponse](#bytebase-v1-ListSettingsResponse) | Lists all workspace settings. Permissions required: bb.settings.list |
| GetSetting | [GetSettingRequest](#bytebase-v1-GetSettingRequest) | [Setting](#bytebase-v1-Setting) | Retrieves a workspace setting by name. Permissions required: bb.settings.getEnvironment for settings/ENVIRONMENT, bb.settings.getWorkspaceProfile for settings/WORKSPACE_PROFILE, bb.settings.get for the others |
| UpdateSetting | [UpdateSettingRequest](#bytebase-v1-UpdateSettingRequest) | [Setting](#bytebase-v1-Setting) | Updates a workspace setting. Permissions required: bb.settings.set |
| TestEmailSetting | [TestEmailSettingRequest](#bytebase-v1-TestEmailSettingRequest) | [TestEmailSettingResponse](#bytebase-v1-TestEmailSettingResponse) | Sends a test email using the provided config (without persisting). Permissions required: bb.settings.set |

 



<a name="v1_actuator_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/actuator_service.proto



<a name="bytebase-v1-ActuatorInfo"></a>

### ActuatorInfo
System information and configuration for the Bytebase instance.
Actuator concept is similar to the Spring Boot Actuator.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| version | [string](#string) |  | The Bytebase server version. |
| git_commit | [string](#string) |  | The git commit hash of the build. |
| saas | [bool](#bool) |  | Whether the Bytebase instance is running in SaaS mode where some features cannot be edited by users. |
| external_url | [string](#string) |  | The external URL where users or webhook callbacks access Bytebase. |
| last_active_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last time any API call was made, refreshed on each request. |
| workspace | [string](#string) |  | The unique identifier for the workspace. Format: workspaces/{id} |
| unlicensed_features | [string](#string) | repeated | List of features that are not licensed. |
| total_instance_count | [int32](#int32) |  | The total number of database instances. |
| external_url_from_flag | [bool](#bool) |  | Whether the external URL is set via command-line flag (and thus cannot be changed via UI). |
| replica_count | [int32](#int32) |  | The number of active replicas (servers sharing the same database). |
| default_project | [string](#string) |  | The default project for unassigned databases. Format: projects/{id} |
| user_count_in_iam | [int32](#int32) |  | The number of users in the workspace IAM (for seat limit display). |
| active_vcs_user_count | [int32](#int32) |  | The number of active VCS users seen in the active window. |
| sample | [SampleInfo](#bytebase-v1-SampleInfo) |  | Sample setup availability and provisioned resources. |
| mcp_setting | [MCPSetting](#bytebase-v1-MCPSetting) |  | The MCP (Model Context Protocol) setting in the current workspace. |
| ai_enabled | [bool](#bool) |  | Whether the workspace AI setting enables the AI agent. |
| ai_sql_review_enabled | [bool](#bool) |  | Whether the workspace AI setting switches the AI SQL review on. A review also needs `ai_enabled`. |






<a name="bytebase-v1-GetActuatorInfoRequest"></a>

### GetActuatorInfoRequest
Request message for getting actuator information.






<a name="bytebase-v1-SampleInfo"></a>

### SampleInfo
SampleInfo describes sample setup availability and provisioned resources.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| available | [bool](#bool) |  | Whether sample setup is currently available. |
| instances | [SampleInfo.Instance](#bytebase-v1-SampleInfo-Instance) | repeated | The provisioned sample instances. |






<a name="bytebase-v1-SampleInfo-Instance"></a>

### SampleInfo.Instance
Instance describes one provisioned sample instance.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance | [string](#string) |  | The provisioned sample instance. Format: instances/{instance} or projects/{project}/instances/{instance} |
| expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The time when the provisioned sample instance expires. |





 

 

 


<a name="bytebase-v1-ActuatorService"></a>

### ActuatorService
ActuatorService manages system health and operational information.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetActuatorInfo | [GetActuatorInfoRequest](#bytebase-v1-GetActuatorInfoRequest) | [ActuatorInfo](#bytebase-v1-ActuatorInfo) | Gets system information and health status of the Bytebase instance. The workspace is resolved from the authenticated session. Permissions required: None (authentication required) |

 



<a name="v1_ai_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/ai_service.proto



<a name="bytebase-v1-AIChatMessage"></a>

### AIChatMessage
A single message in the conversation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [AIChatMessageRole](#bytebase-v1-AIChatMessageRole) |  | The role of the message sender. |
| content | [string](#string) | optional | The text content of the message. Optional for assistant messages that only contain tool calls. |
| tool_calls | [AIChatToolCall](#bytebase-v1-AIChatToolCall) | repeated | Tool calls made by the assistant. Only present in assistant messages. |
| tool_call_id | [string](#string) | optional | The ID of the tool call this message is responding to. Only present in tool messages. |






<a name="bytebase-v1-AIChatRequest"></a>

### AIChatRequest
Request message for AIService.Chat.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| messages | [AIChatMessage](#bytebase-v1-AIChatMessage) | repeated | The conversation messages. |
| tool_definitions | [AIChatToolDefinition](#bytebase-v1-AIChatToolDefinition) | repeated | The tool definitions available to the AI. |






<a name="bytebase-v1-AIChatResponse"></a>

### AIChatResponse
Response message for AIService.Chat.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) | optional | The text content of the AI response. Optional when the response only contains tool calls. |
| tool_calls | [AIChatToolCall](#bytebase-v1-AIChatToolCall) | repeated | Tool calls the AI wants to make. |
| usage | [AIChatUsage](#bytebase-v1-AIChatUsage) | optional | Token usage for this provider call, when available. |
| stop_reason | [AIChatResponse.StopReason](#bytebase-v1-AIChatResponse-StopReason) |  | Why the model stopped. A truncated or blocked response can still carry content. |






<a name="bytebase-v1-AIChatToolCall"></a>

### AIChatToolCall
A tool call made by the AI.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | The unique ID of this tool call. |
| name | [string](#string) |  | The name of the tool to call. |
| arguments | [string](#string) |  | The JSON-encoded arguments to pass to the tool. |
| metadata | [string](#string) | optional | Opaque provider-specific metadata (e.g., Gemini thought_signature). Frontend must echo this back unchanged when sending tool results. |






<a name="bytebase-v1-AIChatToolDefinition"></a>

### AIChatToolDefinition
A tool definition that the AI can invoke.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the tool. |
| description | [string](#string) |  | A description of what the tool does. |
| parameters_schema | [string](#string) |  | The JSON Schema describing the tool&#39;s parameters. |






<a name="bytebase-v1-AIChatUsage"></a>

### AIChatUsage
Token usage for a single AI provider call.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| total_tokens | [int32](#int32) |  | Total tokens used by the provider call. |
| input_tokens | [int32](#int32) | optional | Input tokens used by the provider call, including cached input. |
| output_tokens | [int32](#int32) | optional | Output tokens used by the provider call, including reasoning tokens. |
| cached_input_tokens | [int32](#int32) | optional | Input tokens read from cache. This is a subset of input_tokens. |





 


<a name="bytebase-v1-AIChatMessageRole"></a>

### AIChatMessageRole
Role of a chat message.

| Name | Number | Description |
| ---- | ------ | ----------- |
| AI_CHAT_MESSAGE_ROLE_UNSPECIFIED | 0 | Unspecified role. |
| AI_CHAT_MESSAGE_ROLE_SYSTEM | 1 | System message providing instructions. |
| AI_CHAT_MESSAGE_ROLE_USER | 2 | User message. |
| AI_CHAT_MESSAGE_ROLE_ASSISTANT | 3 | Assistant (AI) message. |
| AI_CHAT_MESSAGE_ROLE_TOOL | 4 | Tool result message. |



<a name="bytebase-v1-AIChatResponse-StopReason"></a>

### AIChatResponse.StopReason
Why the model stopped generating a response.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STOP_REASON_UNSPECIFIED | 0 | The provider did not report why the model stopped. |
| TURN_COMPLETED | 1 | The model completed its turn with an answer or with tool calls. |
| TOKEN_LIMIT | 2 | The response was truncated at a token limit and is incomplete. |
| BLOCKED | 3 | The provider blocked the request or the response, or the model refused to answer. |
| MALFORMED_TOOL_CALL | 4 | The model generated a tool call that the provider could not parse. |
| OTHER | 5 | The model stopped for a reason that no other value names. |


 

 


<a name="bytebase-v1-AIService"></a>

### AIService
AIService provides AI chat capabilities for the page agent.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| Chat | [AIChatRequest](#bytebase-v1-AIChatRequest) | [AIChatResponse](#bytebase-v1-AIChatResponse) | Chat sends a conversation with tool definitions to the configured AI provider and returns the AI response. Permissions required: None (caller must be an end user, not a service account or workload identity) |

 



<a name="v1_iam_policy-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/iam_policy.proto



<a name="bytebase-v1-Binding"></a>

### Binding
Binding associates members with a role and optional conditions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [string](#string) |  | The role that is assigned to the members. Format: roles/{role} |
| members | [string](#string) | repeated | Specifies the principals requesting access for a Bytebase resource. For users, the member should be: user:{email} For groups, the member should be: group:{email} For service accounts, the member should be: serviceAccount:{email} For workload identities, the member should be: workloadIdentity:{email} |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition that is associated with this binding, only used in the project IAM policy. If the condition evaluates to true, then this binding applies to the current request. If the condition evaluates to false, then this binding does not apply to the current request. However, a different role binding might grant the same role to one or more of the principals in this binding. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Support variables: resource.database: the canonical database full name in &#34;instances/{instance}/databases/{database}&#34; or &#34;projects/{project}/instances/{instance}/databases/{database}&#34; format, used by any role with SQL Editor read (e.g. &#34;roles/sqlEditorUser&#34;, &#34;roles/sqlEditorReadUser&#34;), export (bb.sql.export, e.g. &#34;roles/sqlEditorExporter&#34;) or write (bb.sql.ddl / bb.sql.dml) access, support &#34;==&#34; operator. resource.schema_name: the schema name, used by any role with SQL Editor read, export (bb.sql.export) or write (bb.sql.ddl / bb.sql.dml) access; for writes it is evaluated per write-target table, support &#34;==&#34; operator. resource.table_name: the table name, used by any role with SQL Editor read, export (bb.sql.export) or write (bb.sql.ddl / bb.sql.dml) access; for writes it is evaluated per write-target table, support &#34;==&#34; operator. resource.environment_id: the environment to allow the DDL/DML operation in the SQL Editor, only works for the role with bb.sql.ddl or bb.sql.dml permissions. Support &#34;in&#34; operator. request.time: the expiration. Only support &#34;&lt;&#34; operation in `request.time &lt; timestamp(&#34;{ISO datetime string format}&#34;)`.

Known limitations of table/schema-scoped DDL/DML grants: - The scope only gates the write target, not the read sources of a write: e.g. `INSERT INTO granted_table SELECT * FROM other_table` may read `other_table` without a grant on it, so a table-scoped write grant is not an exfiltration boundary. - It must be paired with a database/project-level read grant: a table-scoped grant alone does not satisfy the SQL Editor query method permission (bb.databases.get). - A resource.schema_name-scoped grant only authorizes a write whose schema is unambiguous — qualify the table (schema.table) or select the schema for the SQL Editor session. An unqualified write whose effective schema cannot be determined ahead of execution is denied (qualify it, or use a table-only grant). - Multi-statement batches are authorized at the database level: an earlier statement can rebind the session&#39;s default schema or database mid-batch, so per-table/schema scoping is dropped and a table/schema-scoped grant requires a database-level grant. The database-level check is still per target database — a qualified cross-database write is gated by a grant on its own database, not the request database — but an unqualified write whose session default is rebound mid-batch is evaluated against the database it literally names, so qualify cross-database writes or run them as single statements. - A write target in a different project than the SQL-Editor session&#39;s database is denied: the per-target check evaluates the session project&#39;s IAM policy, so a cross-project write is failed closed (to write it, open the SQL Editor on a database in the target project). - Enforcement is on the statement&#39;s literal write target; writes routed elsewhere by a view/synonym, or into a temporary schema (e.g. pg_temp), are evaluated against what the statement names, not the ultimate base object. - Write-target gating uses an ALLOWLIST of statement types the resolver models. It does NOT cover every syntactically-identifiable cross-database write; statement types off the allowlist are authorized against the request database. The allowlist is: - Modeled table/data writes (per-table/schema-scopable): INSERT/UPDATE/DELETE/TRUNCATE/MERGE, LOAD DATA, IMPORT INTO, CREATE TABLE AS / SELECT INTO, and table-level CREATE/DROP/ALTER/RENAME/index. - Modeled non-table object DDL (gated at the DATABASE level by the object&#39;s own explicit database/schema qualifier; an unqualified name keeps the request-database check): CREATE/ALTER/DROP of view, procedure/function/routine, trigger, sequence, synonym, type, and (Oracle) package and cluster; plus Oracle ALTER/DROP MATERIALIZED VIEW (Oracle CREATE MATERIALIZED VIEW is not modeled — see below). NOT modeled (these fall back to the request-database check, so a qualified cross-database one is authorized against the request database): MySQL CREATE TRIGGER and CREATE/ALTER/DROP EVENT (bare-string AST names); MSSQL ALTER of view/procedure/function/trigger (no ALTER node in the grammar); Oracle CREATE MATERIALIZED VIEW and the niche object DDL — dimension, attribute dimension, hierarchy, analytic view, JSON duality view, materialized zonemap, operator, in-memory join group, property graph, vector index, index type, domain; COPY ... FROM; and engine-specific bulk-load / deprecated text writes. A structural &#34;write-target object database&#34; extraction layer to remove this allowlist dependence is tracked as a follow-up. - Out of scope (read sources / indirect effects): the tables a write READS (INSERT … SELECT, MERGE … USING, CREATE TABLE AS … SELECT) and objects reached indirectly via views/synonyms/function bodies/triggers are NOT gated. Invariant: for a statement ON the modeled allowlist that explicitly names a different database as its write target, the ACL uses that target database, not the request database. Statement types OFF the allowlist are authorized against the request database.

For example: resource.database == &#34;instances/local-pg/databases/postgres&#34; &amp;&amp; resource.schema_name in [&#34;public&#34;,&#34;another_schema&#34;] resource.database == &#34;instances/local-pg/databases/bytebase&#34; &amp;&amp; resource.schema_name == &#34;public&#34; &amp;&amp; resource.table_name in [&#34;audit_log&#34;] resource.database == &#34;instances/local-pg/databases/postgres&#34; &amp;&amp; resource.environment_id in [&#34;test&#34;] request.time &lt; timestamp(&#34;2025-04-26T11:24:48.655Z&#34;) |
| parsed_expr | [google.api.expr.v1alpha1.Expr](#google-api-expr-v1alpha1-Expr) |  | The parsed expression of the condition. |






<a name="bytebase-v1-BindingDelta"></a>

### BindingDelta
A single change to a binding.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| action | [BindingDelta.Action](#bytebase-v1-BindingDelta-Action) |  | The action that was performed on a Binding. |
| role | [string](#string) |  | Role that is assigned to `members`. For example, `roles/projectOwner`. |
| member | [string](#string) |  | Follows the same format of Binding.members. |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition that is associated with this binding. |






<a name="bytebase-v1-GetIamPolicyRequest"></a>

### GetIamPolicyRequest
Request message for getting an IAM policy.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resource | [string](#string) |  | The name of the resource to get the IAM policy. Format: projects/{project} Format: workspaces/{workspace} |






<a name="bytebase-v1-IamPolicy"></a>

### IamPolicy
IAM policy that binds members to roles.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bindings | [Binding](#bytebase-v1-Binding) | repeated | Collection of binding. A binding binds one or more project members to a single project role. |
| etag | [string](#string) |  | The current etag of the policy, returned by GetIamPolicy and SetIamPolicy. Sending it back on SetIamPolicy makes the write conditional: if the policy changed since the read, the call returns ABORTED. Omitting it applies the write unconditionally, overwriting any concurrent change (AIP-154). |






<a name="bytebase-v1-PolicyDelta"></a>

### PolicyDelta
Describes changes between two IAM policies.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| binding_deltas | [BindingDelta](#bytebase-v1-BindingDelta) | repeated | The delta for Bindings between two policies. |






<a name="bytebase-v1-SetIamPolicyRequest"></a>

### SetIamPolicyRequest
Request message for setting an IAM policy.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resource | [string](#string) |  | The name of the resource to set the IAM policy. Format: projects/{project} Format: workspaces/{workspace} |
| policy | [IamPolicy](#bytebase-v1-IamPolicy) |  |  |
| etag | [string](#string) |  | The current etag of the policy. Equivalent to setting `policy.etag`; supplying both with different values returns INVALID_ARGUMENT. |





 


<a name="bytebase-v1-BindingDelta-Action"></a>

### BindingDelta.Action
Type of action performed on a binding.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ACTION_UNSPECIFIED | 0 | Unspecified action. |
| ADD | 1 | Add a binding. |
| REMOVE | 2 | Remove a binding. |


 

 

 



<a name="v1_audit_log_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/audit_log_service.proto



<a name="bytebase-v1-AuditData"></a>

### AuditData
Additional audit data specific to certain operations.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| policy_delta | [PolicyDelta](#bytebase-v1-PolicyDelta) |  | Changes to IAM policies. |






<a name="bytebase-v1-AuditLog"></a>

### AuditLog
Audit log entry recording system activity or API call.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the log. Formats: - projects/{project}/auditLogs/{uid} - workspaces/{workspace}/auditLogs/{uid} |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The timestamp when the audit log was created. |
| actor | [string](#string) |  | The principal who performed the action. Formats: users/{email}, serviceAccounts/{email}, or workloadIdentities/{email} |
| method | [string](#string) |  | The method or action being audited. For example: /bytebase.v1.SQLService/Query or bb.project.repository.push |
| severity | [AuditLog.Severity](#bytebase-v1-AuditLog-Severity) |  | The severity level of this audit log entry. |
| resource | [string](#string) |  | The resource associated with this audit log. |
| request | [string](#string) |  | The request payload in JSON format. |
| response | [string](#string) |  | The response payload in JSON format. Some fields may be omitted if they are too large or contain sensitive information. |
| status | [google.rpc.Status](#google-rpc-Status) |  | The status of the operation. |
| latency | [google.protobuf.Duration](#google-protobuf-Duration) |  | The duration of the operation. |
| service_data | [google.protobuf.Any](#google-protobuf-Any) |  | Service-specific metadata about the request, response, and activities. |
| request_metadata | [RequestMetadata](#bytebase-v1-RequestMetadata) |  | Metadata about the request context. |
| mcp_delegation | [MCPDelegation](#bytebase-v1-MCPDelegation) |  | MCP delegation provenance. Present exactly when the audited call arrived through the MCP server&#39;s delegated credential; never set for public API calls. Presence of this message is the MCP-origin marker. |
| federated_identity | [FederatedIdentity](#bytebase-v1-FederatedIdentity) |  | The external workload behind a workload identity. Set on a successful token exchange and on every call made with the token it issued. |






<a name="bytebase-v1-ExportAuditLogsRequest"></a>

### ExportAuditLogsRequest
Request message for exporting audit logs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  |  |
| filter | [string](#string) |  | The filter of the log. It should be a valid CEL expression. Check the filter field in the SearchAuditLogsRequest message. |
| order_by | [string](#string) |  | The order by of the log. Only support order by create_time. The default sorting order is ascending. For example: - order_by = &#34;create_time asc&#34; - order_by = &#34;create_time desc&#34; |
| format | [ExportFormat](#bytebase-v1-ExportFormat) |  | The export format. |
| page_size | [int32](#int32) |  | The maximum number of logs to return. The service may return fewer than this value. If unspecified, at most 10 log entries will be returned. The maximum value is 5000; values above 5000 will be coerced to 5000. |
| page_token | [string](#string) |  | A page token, received from a previous `ExportAuditLogs` call. Provide this to retrieve the subsequent page. |






<a name="bytebase-v1-ExportAuditLogsResponse"></a>

### ExportAuditLogsResponse
Response message for exporting audit logs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  | The exported audit log content in the requested format. |
| next_page_token | [string](#string) |  | A token to retrieve next page of log entities. Pass this value in the page_token field in the subsequent call to retrieve the next page of log entities. |






<a name="bytebase-v1-FederatedIdentity"></a>

### FederatedIdentity
The verified OIDC identity a workload identity token was exchanged for.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issuer | [string](#string) |  | The token&#39;s &#34;iss&#34; claim, e.g. &#34;https://token.actions.githubusercontent.com&#34;. |
| subject | [string](#string) |  | The token&#39;s &#34;sub&#34; claim, e.g. &#34;repo:my-org/app:ref:refs/heads/main&#34;. |






<a name="bytebase-v1-MCPDelegation"></a>

### MCPDelegation
Provenance of a call that reached the API through the MCP (Model Context
Protocol) server&#39;s delegated credential. The values are copied verbatim from
the verified credential&#39;s grant state; empty fields record that the grant
stored nothing (legacy sessions), never a resolved or synthesized value.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| scope | [string](#string) |  | The OAuth2 grant&#39;s consented scope, e.g. &#34;mcp:read-only&#34;. Empty when the grant recorded no scope. |
| resource | [string](#string) |  | The grant&#39;s stored MCP resource URI. Empty for pre-grant legacy sessions. |
| client_id | [string](#string) |  | The OAuth2 client the grant was consented to. Empty for legacy web-session tokens at /mcp. |
| correlation_id | [string](#string) |  | Correlates the audit rows an MCP session produces. Minted at the /mcp boundary and session-scoped: the MCP SDK hands tool handlers the initialize-time context, so one MCP session carries one correlation ID across all of its tool calls. |






<a name="bytebase-v1-RequestMetadata"></a>

### RequestMetadata
Metadata about the incoming request.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| caller_ip | [string](#string) |  | The IP address of the request originator. |
| caller_supplied_user_agent | [string](#string) |  | The user agent string provided by the caller. This is supplied by the client and is not authenticated. |






<a name="bytebase-v1-SearchAuditLogsRequest"></a>

### SearchAuditLogsRequest
Request message for searching audit logs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  |  |
| filter | [string](#string) |  | The filter of the log. It should be a valid CEL expression. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - method: the API name, can be found in the docs. Usually &#34;/bytebase.v1.…&#34;, for example &#34;/bytebase.v1.UserService/CreateUser&#34;; entries written outside the v1 API carry their own prefix, such as &#34;/bytebase.mcp.Session/Authorize&#34; or &#34;/bytebase.cli.Recovery/ResetUserPassword&#34;. Support &#34;==&#34; operator. - resource: the resource the entry is about, support &#34;==&#34; operator. - severity: support &#34;==&#34; operator, check Severity enum in AuditLog message for values. - actor: the actor, in users/{email}, serviceAccounts/{email}, or workloadIdentities/{email} format. Support &#34;==&#34; operator. - create_time: support &#34;&gt;=&#34; and &#34;&lt;=&#34; operator. - mcp: true selects the entries MCP produced, false the rest. A boolean, not a string. Support &#34;==&#34; operator. - mcp_correlation_id: the MCP session an entry belongs to, taken from an entry&#39;s mcp_delegation.correlation_id. Support &#34;==&#34; operator. Entries MCP produced outside a session — a refused connection or consent — carry none and match no value here. - federated_subject: the external subject behind a workload identity, taken from an entry&#39;s federated_identity.subject. Support &#34;==&#34; operator.

For example: - filter = &#34;method == &#39;/bytebase.v1.SQLService/Query&#39;&#34; - filter = &#34;method == &#39;/bytebase.v1.SQLService/Query&#39; &amp;&amp; severity == &#39;ERROR&#39;&#34; - filter = &#34;method == &#39;/bytebase.v1.SQLService/Query&#39; &amp;&amp; severity == &#39;ERROR&#39; &amp;&amp; actor == &#39;users/bb@bytebase.com&#39;&#34; - filter = &#34;method == &#39;/bytebase.v1.SQLService/Query&#39; &amp;&amp; severity == &#39;ERROR&#39; &amp;&amp; create_time &lt;= &#39;2021-01-01T00:00:00Z&#39; &amp;&amp; create_time &gt;= &#39;2020-01-01T00:00:00Z&#39;&#34; - filter = &#34;mcp == true&#34; - filter = &#34;mcp_correlation_id == &#39;0b7f1a3c-1d2e-4f56-8a90-1b2c3d4e5f60&#39;&#34; - filter = &#34;federated_subject == &#39;repo:my-org/app:ref:refs/heads/main&#39;&#34; |
| order_by | [string](#string) |  | The order by of the log. Only support order by create_time. The default sorting order is ascending. For example: - order_by = &#34;create_time asc&#34; - order_by = &#34;create_time desc&#34; |
| page_size | [int32](#int32) |  | The maximum number of logs to return. The service may return fewer than this value. If unspecified, at most 10 log entries will be returned. The maximum value is 5000; values above 5000 will be coerced to 5000. |
| page_token | [string](#string) |  | A page token, received from a previous `SearchLogs` call. Provide this to retrieve the subsequent page. |






<a name="bytebase-v1-SearchAuditLogsResponse"></a>

### SearchAuditLogsResponse
Response message for searching audit logs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| audit_logs | [AuditLog](#bytebase-v1-AuditLog) | repeated |  |
| next_page_token | [string](#string) |  | A token to retrieve next page of log entities. Pass this value in the page_token field in the subsequent call to retrieve the next page of log entities. |





 


<a name="bytebase-v1-AuditLog-Severity"></a>

### AuditLog.Severity
Severity level for audit log entries.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SEVERITY_UNSPECIFIED | 0 | Unspecified severity level. |
| DEBUG | 1 | Debug-level information. |
| INFO | 2 | Informational messages. |
| NOTICE | 3 | Notable events. |
| WARNING | 4 | Warning conditions. |
| ERROR | 5 | Error conditions. |
| CRITICAL | 6 | Critical conditions. |
| ALERT | 7 | Action must be taken immediately. |
| EMERGENCY | 8 | System is unusable. |


 

 


<a name="bytebase-v1-AuditLogService"></a>

### AuditLogService
AuditLogService manages audit logs for system activities and API calls.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| SearchAuditLogs | [SearchAuditLogsRequest](#bytebase-v1-SearchAuditLogsRequest) | [SearchAuditLogsResponse](#bytebase-v1-SearchAuditLogsResponse) | Searches audit logs with optional filtering and pagination. Permissions required: bb.auditLogs.search |
| ExportAuditLogs | [ExportAuditLogsRequest](#bytebase-v1-ExportAuditLogsRequest) | [ExportAuditLogsResponse](#bytebase-v1-ExportAuditLogsResponse) | Exports audit logs in a specified format for external analysis. Permissions required: bb.auditLogs.export |

 



<a name="v1_idp_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/idp_service.proto



<a name="bytebase-v1-CreateIdentityProviderRequest"></a>

### CreateIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_provider | [IdentityProvider](#bytebase-v1-IdentityProvider) |  | The identity provider to create. |
| identity_provider_id | [string](#string) |  | The ID to use for the identity provider, which will become the final component of the identity provider&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z][0-9]-/. |
| validate_only | [bool](#bool) |  | If set to true, the request will be validated without actually creating the identity provider. |






<a name="bytebase-v1-DeleteIdentityProviderRequest"></a>

### DeleteIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the identity provider to delete. Format: idps/{identity_provider} |






<a name="bytebase-v1-FieldMapping"></a>

### FieldMapping
FieldMapping saves the field names from user info API of identity provider.
As we save all raw json string of user info response data into `principal.idp_user_info`,
we can extract the relevant data based with `FieldMapping`.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identifier | [string](#string) |  | Identifier is the field name of the unique identifier in 3rd-party idp user info. Required. |
| display_name | [string](#string) |  | DisplayName is the field name of display name in 3rd-party idp user info. Optional. |
| phone | [string](#string) |  | Phone is the field name of primary phone in 3rd-party idp user info. Optional. |
| groups | [string](#string) |  | Groups is the field name of groups in 3rd-party idp user info. Optional. Mainly used for OIDC: https://developer.okta.com/docs/guides/customize-tokens-groups-claim/main/ |






<a name="bytebase-v1-GetIdentityProviderRequest"></a>

### GetIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the identity provider to retrieve. Format: idps/{idp} |






<a name="bytebase-v1-IdentityProvider"></a>

### IdentityProvider



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the identity provider. Format: idps/{idp} |
| title | [string](#string) |  | The display title of the identity provider. |
| domain | [string](#string) |  | The domain for email matching when using this identity provider. |
| type | [IdentityProviderType](#bytebase-v1-IdentityProviderType) |  | The type of identity provider protocol. |
| config | [IdentityProviderConfig](#bytebase-v1-IdentityProviderConfig) |  | The configuration details for the identity provider. |






<a name="bytebase-v1-IdentityProviderConfig"></a>

### IdentityProviderConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| oauth2_config | [OAuth2IdentityProviderConfig](#bytebase-v1-OAuth2IdentityProviderConfig) |  | OAuth2 protocol configuration. |
| oidc_config | [OIDCIdentityProviderConfig](#bytebase-v1-OIDCIdentityProviderConfig) |  | OIDC protocol configuration. |
| ldap_config | [LDAPIdentityProviderConfig](#bytebase-v1-LDAPIdentityProviderConfig) |  | LDAP protocol configuration. |






<a name="bytebase-v1-LDAPIdentityProviderConfig"></a>

### LDAPIdentityProviderConfig
LDAPIdentityProviderConfig is the structure for LDAP identity provider config.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| host | [string](#string) |  | Host is the hostname or IP address of the LDAP server, e.g., &#34;ldap.example.com&#34;. |
| port | [int32](#int32) |  | Port is the port number of the LDAP server, e.g., 389. When not set, the default port of the corresponding security protocol will be used, i.e. 389 for StartTLS and 636 for LDAPS. |
| skip_tls_verify | [bool](#bool) |  | SkipTLSVerify controls whether to skip TLS certificate verification. |
| bind_dn | [string](#string) |  | BindDN is the DN of the user to bind as a service account to perform search requests. |
| bind_password | [string](#string) |  | BindPassword is the password of the user to bind as a service account. |
| base_dn | [string](#string) |  | BaseDN is the base DN to search for users, e.g., &#34;ou=users,dc=example,dc=com&#34;. |
| user_filter | [string](#string) |  | UserFilter is the filter to search for users, e.g., &#34;(uid=%s)&#34;. |
| security_protocol | [LDAPIdentityProviderConfig.SecurityProtocol](#bytebase-v1-LDAPIdentityProviderConfig-SecurityProtocol) |  | SecurityProtocol is the security protocol to be used for establishing connections with the LDAP server. |
| field_mapping | [FieldMapping](#bytebase-v1-FieldMapping) |  | FieldMapping is the mapping of the user attributes returned by the LDAP server. |






<a name="bytebase-v1-LDAPIdentityProviderTestRequestContext"></a>

### LDAPIdentityProviderTestRequestContext



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| username | [string](#string) |  | The username of a directory user, substituted into the user filter. |
| password | [string](#string) |  | The password of the directory user. |






<a name="bytebase-v1-ListIdentityProvidersRequest"></a>

### ListIdentityProvidersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent workspace whose identity providers should be listed. It must be the workspace the caller&#39;s credential belongs to. Format: workspaces/{workspace} |






<a name="bytebase-v1-ListIdentityProvidersResponse"></a>

### ListIdentityProvidersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_providers | [IdentityProvider](#bytebase-v1-IdentityProvider) | repeated | The identity providers from the specified request. |






<a name="bytebase-v1-OAuth2IdentityProviderConfig"></a>

### OAuth2IdentityProviderConfig
OAuth2IdentityProviderConfig is the structure for OAuth2 identity provider config.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| auth_url | [string](#string) |  | The authorization endpoint URL for OAuth2 flow. |
| token_url | [string](#string) |  | The token endpoint URL for exchanging authorization code. |
| user_info_url | [string](#string) |  | The user information endpoint URL. |
| client_id | [string](#string) |  | The OAuth2 client identifier. |
| client_secret | [string](#string) |  | The OAuth2 client secret for authentication. |
| scopes | [string](#string) | repeated | The list of OAuth2 scopes to request. |
| field_mapping | [FieldMapping](#bytebase-v1-FieldMapping) |  | Mapping configuration for user attributes from OAuth2 response. |
| skip_tls_verify | [bool](#bool) |  | Whether to skip TLS certificate verification. |
| auth_style | [OAuth2AuthStyle](#bytebase-v1-OAuth2AuthStyle) |  | The authentication style for client credentials. |






<a name="bytebase-v1-OAuth2IdentityProviderTestRequestContext"></a>

### OAuth2IdentityProviderTestRequestContext



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  | Authorize code from website. |






<a name="bytebase-v1-OIDCIdentityProviderConfig"></a>

### OIDCIdentityProviderConfig
OIDCIdentityProviderConfig is the structure for OIDC identity provider config.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issuer | [string](#string) |  | The OIDC issuer URL for the identity provider. |
| client_id | [string](#string) |  | The OIDC client identifier. |
| client_secret | [string](#string) |  | The OIDC client secret for authentication. |
| scopes | [string](#string) | repeated | The scopes that the OIDC provider supports. Should be fetched from the well-known configuration file of the OIDC provider. |
| field_mapping | [FieldMapping](#bytebase-v1-FieldMapping) |  | Mapping configuration for user attributes from OIDC claims. |
| skip_tls_verify | [bool](#bool) |  | Whether to skip TLS certificate verification. |
| auth_style | [OAuth2AuthStyle](#bytebase-v1-OAuth2AuthStyle) |  | The authentication style for client credentials. |
| auth_endpoint | [string](#string) |  | The authorization endpoint of the OIDC provider. Should be fetched from the well-known configuration file of the OIDC provider. |






<a name="bytebase-v1-OIDCIdentityProviderTestRequestContext"></a>

### OIDCIdentityProviderTestRequestContext



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  | Authorize code from OIDC provider. |






<a name="bytebase-v1-TestIdentityProviderRequest"></a>

### TestIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_provider | [IdentityProvider](#bytebase-v1-IdentityProvider) |  | The identity provider to test connection including uncreated. |
| oauth2_context | [OAuth2IdentityProviderTestRequestContext](#bytebase-v1-OAuth2IdentityProviderTestRequestContext) |  |  |
| oidc_context | [OIDCIdentityProviderTestRequestContext](#bytebase-v1-OIDCIdentityProviderTestRequestContext) |  | OIDC authentication context for test connection. |
| ldap_context | [LDAPIdentityProviderTestRequestContext](#bytebase-v1-LDAPIdentityProviderTestRequestContext) |  | LDAP credentials context for test connection. |






<a name="bytebase-v1-TestIdentityProviderResponse"></a>

### TestIdentityProviderResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| claims | [TestIdentityProviderResponse.ClaimsEntry](#bytebase-v1-TestIdentityProviderResponse-ClaimsEntry) | repeated | The map of claims returned by the identity provider. |
| user_info | [TestIdentityProviderResponse.UserInfoEntry](#bytebase-v1-TestIdentityProviderResponse-UserInfoEntry) | repeated | The matched user info from the claims. |






<a name="bytebase-v1-TestIdentityProviderResponse-ClaimsEntry"></a>

### TestIdentityProviderResponse.ClaimsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-TestIdentityProviderResponse-UserInfoEntry"></a>

### TestIdentityProviderResponse.UserInfoEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-UpdateIdentityProviderRequest"></a>

### UpdateIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_provider | [IdentityProvider](#bytebase-v1-IdentityProvider) |  | The identity provider to update.

The identity provider&#39;s `name` field is used to identify the identity provider to update. Format: idps/{identity_provider} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the identity provider is not found, a new identity provider will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-IdentityProviderType"></a>

### IdentityProviderType


| Name | Number | Description |
| ---- | ------ | ----------- |
| IDENTITY_PROVIDER_TYPE_UNSPECIFIED | 0 | Unspecified identity provider type. |
| OAUTH2 | 1 | OAuth 2.0 authentication protocol. |
| OIDC | 2 | OpenID Connect authentication protocol. |
| LDAP | 3 | LDAP directory service authentication. |



<a name="bytebase-v1-LDAPIdentityProviderConfig-SecurityProtocol"></a>

### LDAPIdentityProviderConfig.SecurityProtocol


| Name | Number | Description |
| ---- | ------ | ----------- |
| SECURITY_PROTOCOL_UNSPECIFIED | 0 |  |
| START_TLS | 1 | StartTLS is the security protocol that starts with an unencrypted connection and then upgrades to TLS. |
| LDAPS | 2 | LDAPS is the security protocol that uses TLS from the beginning. |



<a name="bytebase-v1-OAuth2AuthStyle"></a>

### OAuth2AuthStyle


| Name | Number | Description |
| ---- | ------ | ----------- |
| OAUTH2_AUTH_STYLE_UNSPECIFIED | 0 |  |
| IN_PARAMS | 1 | IN_PARAMS sends the &#34;client_id&#34; and &#34;client_secret&#34; in the POST body as application/x-www-form-urlencoded parameters. |
| IN_HEADER | 2 | IN_HEADER sends the client_id and client_password using HTTP Basic Authorization. This is an optional style described in the OAuth2 RFC 6749 section 2.3.1. |


 

 


<a name="bytebase-v1-IdentityProviderService"></a>

### IdentityProviderService
IdentityProviderService manages external identity providers for SSO authentication.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetIdentityProvider | [GetIdentityProviderRequest](#bytebase-v1-GetIdentityProviderRequest) | [IdentityProvider](#bytebase-v1-IdentityProvider) | Gets an identity provider by name. Permissions required: bb.identityProviders.get |
| ListIdentityProviders | [ListIdentityProvidersRequest](#bytebase-v1-ListIdentityProvidersRequest) | [ListIdentityProvidersResponse](#bytebase-v1-ListIdentityProvidersResponse) | Lists the identity providers configured for the caller&#39;s workspace. The login page reads AuthService.GetAuthenticationInfo instead, which publishes only the fields a browser needs to start an SSO redirect.

Returns the same representation as GetIdentityProvider — secrets redacted, the rest of the configuration included — so granting bb.identityProviders.list conveys configuration read over the whole collection, not merely the names in it. Permissions required: bb.identityProviders.list |
| CreateIdentityProvider | [CreateIdentityProviderRequest](#bytebase-v1-CreateIdentityProviderRequest) | [IdentityProvider](#bytebase-v1-IdentityProvider) | Creates a new identity provider. Permissions required: bb.identityProviders.create |
| UpdateIdentityProvider | [UpdateIdentityProviderRequest](#bytebase-v1-UpdateIdentityProviderRequest) | [IdentityProvider](#bytebase-v1-IdentityProvider) | Updates an identity provider. Permissions required: bb.identityProviders.update When allow_missing=true, also requires: bb.identityProviders.create |
| DeleteIdentityProvider | [DeleteIdentityProviderRequest](#bytebase-v1-DeleteIdentityProviderRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes an identity provider. Permissions required: bb.identityProviders.delete |
| TestIdentityProvider | [TestIdentityProviderRequest](#bytebase-v1-TestIdentityProviderRequest) | [TestIdentityProviderResponse](#bytebase-v1-TestIdentityProviderResponse) | Tests the connection and configuration of an identity provider. Permissions required: bb.identityProviders.update |

 



<a name="v1_user_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/user_service.proto



<a name="bytebase-v1-BatchGetUsersRequest"></a>

### BatchGetUsersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| names | [string](#string) | repeated | The user names to retrieve. Format: users/{email} |






<a name="bytebase-v1-BatchGetUsersResponse"></a>

### BatchGetUsersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [User](#bytebase-v1-User) | repeated | One user per requested name, in the same order as `names`. |






<a name="bytebase-v1-ChangePasswordRequest"></a>

### ChangePasswordRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. Must be the caller&#39;s own name. |
| new_password | [string](#string) |  |  |
| credential | [CredentialProof](#bytebase-v1-CredentialProof) |  |  |






<a name="bytebase-v1-ConfirmRecoveryCodesRequest"></a>

### ConfirmRecoveryCodesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. Must be the caller&#39;s own name. |
| pending_version | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The pending_version of the codes being confirmed. Confirming promotes exactly the set this version identifies, or nothing. |
| credential | [CredentialProof](#bytebase-v1-CredentialProof) |  |  |
| otp_code | [string](#string) |  | Required for first-time enrollment, rejected otherwise. A *fresh* code, not the one EnableMFA took. |






<a name="bytebase-v1-CreateUserRequest"></a>

### CreateUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [User](#bytebase-v1-User) |  | The user to create. |






<a name="bytebase-v1-CredentialProof"></a>

### CredentialProof
One proof that the caller currently controls a credential on the account.
Exactly one field must be set; enforced in the handler.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| current_password | [string](#string) |  | The account&#39;s current password. Refused by a factor-touching method while a live MFA factor exists. |
| otp_code | [string](#string) |  | A live code from the account&#39;s enrolled TOTP authenticator. |
| recovery_code | [string](#string) |  | A single-use MFA recovery code. |
| email_code | [string](#string) |  | A one-time code from RequestReauthCode. Bytebase Cloud only, and only while the account has no live MFA factor. |






<a name="bytebase-v1-DeleteUserRequest"></a>

### DeleteUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user to delete. Format: users/{email} |






<a name="bytebase-v1-DisableMFARequest"></a>

### DisableMFARequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. The caller&#39;s own, or another user&#39;s with bb.users.update. |
| credential | [CredentialProof](#bytebase-v1-CredentialProof) |  | Required for a self-service call against a live factor, and then only otp_code or recovery_code. Unused on an admin-assisted call. |






<a name="bytebase-v1-EnableMFARequest"></a>

### EnableMFARequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. Must be the caller&#39;s own name. |
| otp_code | [string](#string) |  | A code from the authenticator the pending secret was just added to. |
| pending_version | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The pending_version this enrollment was minted with. |
| credential | [CredentialProof](#bytebase-v1-CredentialProof) |  | Proof of the *existing* factor, not the new device above. Required for a rotation, and for first-time enrollment on an account with a password. |






<a name="bytebase-v1-GetUserRequest"></a>

### GetUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user to retrieve. Format: users/{email} |






<a name="bytebase-v1-ListUsersRequest"></a>

### ListUsersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of users to return. The service may return fewer than this value. If unspecified, at most 10 users will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListUsers` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListUsers` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted users if specified. |
| filter | [string](#string) |  | Filter is used to filter users returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - name: the user name, support &#34;==&#34; and &#34;.contains()&#34; operator. - email: the user email, support &#34;==&#34;, &#34;in [xx]&#34; and &#34;.contains()&#34; operator. - state: check State enum for values, support &#34;==&#34; operator. - project: the project full name in &#34;projects/{id}&#34; format, support &#34;==&#34; operator.

For example: name == &#34;ed&#34; name.contains(&#34;ed&#34;) email == &#34;ed@bytebase.com&#34; email in [&#34;ed@bytebase.com&#34;] email.contains(&#34;ed&#34;) state == &#34;DELETED&#34; project == &#34;projects/sample-project&#34; You can combine filter conditions like: name.contains(&#34;ed&#34;) &amp;&amp; project == &#34;projects/sample-project&#34; (name == &#34;ed&#34; || email == &#34;ed@bytebase.com&#34;) &amp;&amp; project == &#34;projects/sample-project&#34; |






<a name="bytebase-v1-ListUsersResponse"></a>

### ListUsersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [User](#bytebase-v1-User) | repeated | The users from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-RegenerateRecoveryCodesRequest"></a>

### RegenerateRecoveryCodesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. Must be the caller&#39;s own name. |






<a name="bytebase-v1-RegenerateRecoveryCodesResponse"></a>

### RegenerateRecoveryCodesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| recovery_codes | [string](#string) | repeated | The pending recovery codes, shown once for the caller to save. |
| pending_version | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Identifies this mint; see StartMFAEnrollmentResponse.pending_version. |






<a name="bytebase-v1-RequestReauthCodeRequest"></a>

### RequestReauthCodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. Must be the caller&#39;s own name. |






<a name="bytebase-v1-StartMFAEnrollmentRequest"></a>

### StartMFAEnrollmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{email}. Must be the caller&#39;s own name. |






<a name="bytebase-v1-StartMFAEnrollmentResponse"></a>

### StartMFAEnrollmentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| otp_secret | [string](#string) |  | The pending TOTP secret. The only response that carries it — it is never readable from the User resource. |
| recovery_codes | [string](#string) | repeated | The pending recovery codes, shown once for the caller to save. |
| expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When this enrollment stops being confirmable. |
| pending_version | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Identifies this mint. Echo it back to EnableMFA and ConfirmRecoveryCodes; a mint from another tab or device replaces the pending state, and those methods refuse a version that is no longer the pending one rather than promoting something this caller never saw. |






<a name="bytebase-v1-UndeleteUserRequest"></a>

### UndeleteUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted user. Format: users/{email} |






<a name="bytebase-v1-UpdateEmailRequest"></a>

### UpdateEmailRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user whose email to update. Format: users/{email} Note: This is the current (old) email address. The new email is specified in the &#39;email&#39; field. |
| email | [string](#string) |  | The new email address. |






<a name="bytebase-v1-UpdateUserRequest"></a>

### UpdateUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [User](#bytebase-v1-User) |  | The user to update.

The user&#39;s `name` field is used to identify the user to update. Format: users/{email} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the user is not found, a new user will be created. In this situation, `update_mask` is ignored. |






<a name="bytebase-v1-User"></a>

### User



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user. Format: users/{email} |
| state | [State](#bytebase-v1-State) |  | The lifecycle state of the user account. |
| email | [string](#string) |  | The email address of the user, used for login and notifications. |
| title | [string](#string) |  | The display title or full name of the user. |
| password | [string](#string) |  | The password for authentication. Only used during user creation or password updates. |
| mfa_enabled | [bool](#bool) |  | Whether the user has a live MFA factor. Set by ConfirmRecoveryCodes and DisableMFA, never by an update. |
| phone | [string](#string) |  | Should be a valid E.164 compliant phone number. Could be empty. |
| profile | [User.Profile](#bytebase-v1-User-Profile) |  | User profile metadata. |
| groups | [string](#string) | repeated | The groups for the user. Format: groups/{email} |
| workspace | [string](#string) |  | The current workspace. Format: workspaces/{id} |






<a name="bytebase-v1-User-Profile"></a>

### User.Profile



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| last_login_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last time the user successfully logged in. |
| last_change_password_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last time the user changed their password. |
| source | [string](#string) |  | source means where the user comes from. For now we support Entra ID SCIM sync, so the source could be Entra ID. |





 

 

 


<a name="bytebase-v1-UserService"></a>

### UserService
UserService manages user accounts and authentication.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetUser | [GetUserRequest](#bytebase-v1-GetUserRequest) | [User](#bytebase-v1-User) | Get the user. Any authenticated user can get the user. Permissions required: bb.users.get |
| BatchGetUsers | [BatchGetUsersRequest](#bytebase-v1-BatchGetUsersRequest) | [BatchGetUsersResponse](#bytebase-v1-BatchGetUsersResponse) | Get the users in batch. Any authenticated user can batch get users. One resource per requested name, in request order. The first name that does not resolve fails the whole call (AIP-231: no partial response). Permissions required: bb.users.get |
| GetCurrentUser | [.google.protobuf.Empty](#google-protobuf-Empty) | [User](#bytebase-v1-User) | Get the current authenticated user. Permissions required: None |
| ListUsers | [ListUsersRequest](#bytebase-v1-ListUsersRequest) | [ListUsersResponse](#bytebase-v1-ListUsersResponse) | List all users. Any authenticated user can list users. Permissions required: bb.users.list |
| CreateUser | [CreateUserRequest](#bytebase-v1-CreateUserRequest) | [User](#bytebase-v1-User) | Creates a user in the caller&#39;s workspace (admin action, self-hosted only). In SaaS mode, admins should add users via workspace IAM policy instead. Permissions required: bb.users.create |
| UpdateUser | [UpdateUserRequest](#bytebase-v1-UpdateUserRequest) | [User](#bytebase-v1-User) | Updates a user. Users can update their own profile, or users with bb.users.update permission can update any user. Note: Email updates are not supported through this API. Use UpdateEmail instead. Permissions required: bb.users.update (or self) |
| DeleteUser | [DeleteUserRequest](#bytebase-v1-DeleteUserRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a user. Requires bb.users.delete permission with additional validation: the last remaining workspace admin cannot be deleted. Permissions required: bb.users.delete |
| UndeleteUser | [UndeleteUserRequest](#bytebase-v1-UndeleteUserRequest) | [User](#bytebase-v1-User) | Restores a deleted user. Permissions required: bb.users.undelete |
| UpdateEmail | [UpdateEmailRequest](#bytebase-v1-UpdateEmailRequest) | [User](#bytebase-v1-User) | Updates a user&#39;s email address. Permissions required: bb.users.updateEmail |
| RequestReauthCode | [RequestReauthCodeRequest](#bytebase-v1-RequestReauthCodeRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Sends a one-time code to the caller&#39;s own email, usable as CredentialProof.email_code. Bytebase Cloud only, and only while the account has no live MFA factor. Not AuthService.SendEmailLoginCode: that one starts a session, this one proves an existing one. Permissions required: None beyond being signed in as `name`. |
| ChangePassword | [ChangePasswordRequest](#bytebase-v1-ChangePasswordRequest) | [User](#bytebase-v1-User) | Changes the caller&#39;s own password. An administrator resetting someone else&#39;s password uses UpdateUser with the `password` mask instead — that is a different operation with a different audit story, even though both end in a new password hash. Permissions required: None beyond being signed in as `name`. |
| StartMFAEnrollment | [StartMFAEnrollmentRequest](#bytebase-v1-StartMFAEnrollmentRequest) | [StartMFAEnrollmentResponse](#bytebase-v1-StartMFAEnrollmentResponse) | Mints a pending TOTP secret and recovery codes for the caller&#39;s own account and returns them. Nothing goes live until ConfirmRecoveryCodes, so an abandoned enrollment leaves the account exactly as it was. Permissions required: None beyond being signed in as `name`. |
| EnableMFA | [EnableMFARequest](#bytebase-v1-EnableMFARequest) | [User](#bytebase-v1-User) | Verifies an otp_code against the pending enrollment. Nothing is written: this is the step that catches a mistyped authenticator before the caller is shown recovery codes, and promotion happens at ConfirmRecoveryCodes so an account is never MFA-required with codes its owner never saved. Permissions required: None beyond being signed in as `name`. It writes nothing itself, but it is a required step of installing a factor on the account, which is why it is denied on the same grounds as the promotion it precedes. |
| DisableMFA | [DisableMFARequest](#bytebase-v1-DisableMFARequest) | [User](#bytebase-v1-User) | Turns MFA off, clearing the entire MFA config — live and pending state alike. Callers may disable their own; an administrator may disable another user&#39;s with bb.users.update, which is how a locked-out user is recovered. Permissions required: bb.users.update, unless `name` is the caller&#39;s own. |
| RegenerateRecoveryCodes | [RegenerateRecoveryCodesRequest](#bytebase-v1-RegenerateRecoveryCodesRequest) | [RegenerateRecoveryCodesResponse](#bytebase-v1-RegenerateRecoveryCodesResponse) | Mints a pending recovery-code set beside the live one and returns it. The old codes keep working until ConfirmRecoveryCodes promotes these, so a caller who closes the page mid-way is not left without any. Permissions required: None beyond being signed in as `name`. |
| ConfirmRecoveryCodes | [ConfirmRecoveryCodesRequest](#bytebase-v1-ConfirmRecoveryCodesRequest) | [User](#bytebase-v1-User) | Promotes the pending recovery codes. During first-time enrollment this is also where the pending TOTP secret goes live, so the factor and the codes that recover it start existing in the same write. Permissions required: None beyond being signed in as `name`. |

 



<a name="v1_auth_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/auth_service.proto



<a name="bytebase-v1-AuthenticationInfo"></a>

### AuthenticationInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workspace | [string](#string) |  | The workspace used for authentication, when one can be resolved. Format: workspaces/{workspace} |
| restriction | [Restriction](#bytebase-v1-Restriction) |  | The effective authentication restrictions. |
| identity_providers | [LoginIdentityProvider](#bytebase-v1-LoginIdentityProvider) | repeated | The identity providers the login page renders, in display order. |






<a name="bytebase-v1-AuthorizationRequest"></a>

### AuthorizationRequest
AuthorizationRequest is what a browser needs to start an SSO redirect.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| endpoint | [string](#string) |  | The OAuth2 auth_url, or the authorization endpoint from the OIDC issuer&#39;s discovery document. |
| client_id | [string](#string) |  | The OAuth2 or OIDC client identifier. |
| scopes | [string](#string) | repeated | The scopes to request. |






<a name="bytebase-v1-ExchangeTokenRequest"></a>

### ExchangeTokenRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | External OIDC token (JWT) from CI/CD platform. |
| email | [string](#string) |  | Workload Identity email for identifying which identity to authenticate as. Format: {name}@workload.bytebase.com |






<a name="bytebase-v1-ExchangeTokenResponse"></a>

### ExchangeTokenResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| access_token | [string](#string) |  | Bytebase access token. |






<a name="bytebase-v1-GetAuthenticationInfoRequest"></a>

### GetAuthenticationInfoRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workspace | [string](#string) |  | Optional. The workspace whose authentication policy should be returned. Format: workspaces/{workspace} When unset, self-hosted resolves the singleton workspace and SaaS uses the deployment-level defaults. |






<a name="bytebase-v1-IdentityProviderContext"></a>

### IdentityProviderContext
Context for identity provider authentication.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| oauth2_context | [OAuth2IdentityProviderContext](#bytebase-v1-OAuth2IdentityProviderContext) |  | OAuth2 authentication context. |
| oidc_context | [OIDCIdentityProviderContext](#bytebase-v1-OIDCIdentityProviderContext) |  | OpenID Connect authentication context. |






<a name="bytebase-v1-LoginIdentityProvider"></a>

### LoginIdentityProvider
LoginIdentityProvider is an identity provider as the login page sees it.
Deliberately not a view of IdentityProvider: this message is served without
a credential, so every field it exposes is published by hand and no
provider configuration reaches it by default.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the identity provider. Format: idps/{idp} |
| type | [IdentityProviderType](#bytebase-v1-IdentityProviderType) |  | The type of identity provider protocol. |
| title | [string](#string) |  | The display title of the identity provider. |
| authorization_request | [AuthorizationRequest](#bytebase-v1-AuthorizationRequest) |  | The parameters the browser needs to start the authorization redirect. Set for OAUTH2 and OIDC, absent for LDAP, whose bind happens server-side. |






<a name="bytebase-v1-LoginRequest"></a>

### LoginRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  | User&#39;s email address. Bounded so an oversized identity is refused at the edge before any handler runs; the login-attempt lockout keys rows by this value. |
| password | [string](#string) |  | User&#39;s password for authentication. Bounded for abuse only: LDAP directories may accept passwords beyond bcrypt&#39;s 72-byte limit, and the local-password path rejects longer inputs itself. |
| web | [bool](#bool) |  | If true, sets access token and refresh token as HTTP-only cookies instead of returning the token in the response body. Use for browser-based clients. |
| idp_name | [string](#string) |  | The name of the identity provider. Format: idps/{idp} |
| idp_context | [IdentityProviderContext](#bytebase-v1-IdentityProviderContext) |  | The idp_context is used to get the user information from identity provider. |
| otp_code | [string](#string) | optional | The otp_code is used to verify the user&#39;s identity by MFA. |
| recovery_code | [string](#string) | optional | The recovery_code is used to recovery the user&#39;s identity with MFA. |
| mfa_temp_token | [string](#string) | optional | The mfa_temp_token is used to verify the user&#39;s identity by MFA. |
| email_code | [string](#string) | optional | 6-digit code from email for passwordless login/signup. Pairs with `email`. Mutually exclusive with `password` and `idp_name`. |
| workspace | [string](#string) | optional | Preferred workspace to land in after login. If the user is a member of this workspace, the token is issued for it; otherwise falls back to the default resolution (last login workspace → first membership). Typically populated from the ?workspace= query parameter in invite links. Format: workspaces/{workspace} |






<a name="bytebase-v1-LoginResponse"></a>

### LoginResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | Access token for authenticated requests. Only returned when web=false. For web=true, the token is set as an HTTP-only cookie. |
| mfa_temp_token | [string](#string) | optional | Temporary token for MFA verification. |
| require_reset_password | [bool](#bool) |  | Whether user must reset password before continuing. |
| user | [User](#bytebase-v1-User) |  | The user from the successful login. |






<a name="bytebase-v1-LogoutRequest"></a>

### LogoutRequest
Request to logout current user session.






<a name="bytebase-v1-OAuth2IdentityProviderContext"></a>

### OAuth2IdentityProviderContext
OAuth2 authentication context.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  | Authorization code from OAuth2 provider. |






<a name="bytebase-v1-OIDCIdentityProviderContext"></a>

### OIDCIdentityProviderContext
OpenID Connect authentication context.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  | Authorization code from OIDC provider. |






<a name="bytebase-v1-RefreshRequest"></a>

### RefreshRequest
Request to refresh the access token.






<a name="bytebase-v1-RefreshResponse"></a>

### RefreshResponse
Response from refreshing the access token.






<a name="bytebase-v1-ReportActivityRequest"></a>

### ReportActivityRequest







<a name="bytebase-v1-RequestPasswordResetRequest"></a>

### RequestPasswordResetRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  | The email address of the account to reset. Bounded so an oversized identity is refused at the edge before any handler runs; the login-attempt lockout keys rows by this value. |
| workspace | [string](#string) | optional | Optional workspace context captured at send time, used to locate the EMAIL setting, and later (at verify time) for signup gate checks and workspace assignment. Unset for SaaS brand-new signup (no workspace exists yet). Format: workspaces/{workspace} |






<a name="bytebase-v1-ResetPasswordRequest"></a>

### ResetPasswordRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  | The email address of the account. Bounded so an oversized identity is refused at the edge before any handler runs; the login-attempt lockout keys rows by this value. |
| code | [string](#string) |  | The 6-digit code from the reset email. |
| new_password | [string](#string) |  | The new password to set. |






<a name="bytebase-v1-Restriction"></a>

### Restriction



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| disallow_signup | [bool](#bool) |  | Whether self-service user signup is disabled. |
| disallow_password_signin | [bool](#bool) |  | Whether password sign-in is disabled for all end users. |
| password_restriction | [WorkspaceProfileSetting.PasswordRestriction](#bytebase-v1-WorkspaceProfileSetting-PasswordRestriction) |  | Password complexity and restriction requirements. |
| allow_email_code_signin | [bool](#bool) |  | Whether email &#43; 6-digit code signin is enabled for this workspace. |
| password_reset_enabled | [bool](#bool) |  | Whether password reset via email is available for this workspace. True when the workspace (or deployment) has an email setting configured. |






<a name="bytebase-v1-SendEmailLoginCodeRequest"></a>

### SendEmailLoginCodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  | The email address to send the code to. Bounded so an oversized identity is refused at the edge before any handler runs; the login-attempt lockout keys rows by this value. |
| workspace | [string](#string) | optional | Optional workspace context captured at send time, used to locate the EMAIL setting, and later (at verify time) for signup gate checks and workspace assignment. Unset for SaaS brand-new signup (no workspace exists yet). Format: workspaces/{workspace} |






<a name="bytebase-v1-SignupRequest"></a>

### SignupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  | The email for the new account. Bounded so an oversized identity is refused at the edge before any handler runs; the login-attempt lockout keys rows by this value. |
| password | [string](#string) |  | The password for the new account. |
| title | [string](#string) |  | The display name of the user. |






<a name="bytebase-v1-SwitchWorkspaceRequest"></a>

### SwitchWorkspaceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workspace | [string](#string) |  | The target workspace to switch to. Format: workspaces/{workspace} |
| web | [bool](#bool) |  | If true, sets tokens as HTTP-only cookies (browser clients). |
| otp_code | [string](#string) | optional | OTP code for MFA verification. Required if the target workspace enforces MFA. |
| recovery_code | [string](#string) | optional | Recovery code for MFA verification (alternative to otp_code). |
| mfa_temp_token | [string](#string) | optional | Temporary MFA token from a previous SwitchWorkspace call that returned mfa_temp_token. |





 

 

 


<a name="bytebase-v1-AuthService"></a>

### AuthService
AuthService handles user authentication operations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetAuthenticationInfo | [GetAuthenticationInfoRequest](#bytebase-v1-GetAuthenticationInfoRequest) | [AuthenticationInfo](#bytebase-v1-AuthenticationInfo) | Gets everything the login page renders: the sign-in restrictions and the identity providers it offers. Permissions required: None |
| Login | [LoginRequest](#bytebase-v1-LoginRequest) | [LoginResponse](#bytebase-v1-LoginResponse) | Authenticates a user and returns access tokens. Permissions required: None |
| Logout | [LogoutRequest](#bytebase-v1-LogoutRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Logs out the current user session. Permissions required: None |
| ExchangeToken | [ExchangeTokenRequest](#bytebase-v1-ExchangeTokenRequest) | [ExchangeTokenResponse](#bytebase-v1-ExchangeTokenResponse) | Exchanges an external OIDC token for a Bytebase access token. Used by CI/CD pipelines with Workload Identity Federation. Permissions required: None (validates via OIDC token) |
| Signup | [SignupRequest](#bytebase-v1-SignupRequest) | [LoginResponse](#bytebase-v1-LoginResponse) | Registers a new user account. Creates a principal and assigns a workspace: - If the user&#39;s email was pre-invited to a workspace, joins that workspace. - Otherwise, creates a new workspace with the user as admin. Returns access tokens so the user is logged in immediately after signup. |
| Refresh | [RefreshRequest](#bytebase-v1-RefreshRequest) | [RefreshResponse](#bytebase-v1-RefreshResponse) | Refreshes the access token using the refresh token cookie. Permissions required: None (validates via refresh token cookie) |
| ReportActivity | [ReportActivityRequest](#bytebase-v1-ReportActivityRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Reports that a person is using the browser session, which restarts its inactivity timeout. No other request does. It does nothing for a token without a browser session. Permissions required: None |
| SwitchWorkspace | [SwitchWorkspaceRequest](#bytebase-v1-SwitchWorkspaceRequest) | [LoginResponse](#bytebase-v1-LoginResponse) | Switches the current user&#39;s active workspace and issues new tokens. The user must be a member of the target workspace. |
| RequestPasswordReset | [RequestPasswordResetRequest](#bytebase-v1-RequestPasswordResetRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Requests a password reset email for the given email address. Always returns success to avoid leaking whether the email exists. Requires the workspace&#39;s SMTP mail delivery setting; without it the recovery route is an admin password reset. Permissions required: None |
| ResetPassword | [ResetPasswordRequest](#bytebase-v1-ResetPasswordRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Resets the user&#39;s password using a password reset token from email. Permissions required: None (validates via token) |
| SendEmailLoginCode | [SendEmailLoginCodeRequest](#bytebase-v1-SendEmailLoginCodeRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Sends a 6-digit verification code to the email for login/signup. Always returns success (no email enumeration). Enforces 60-sec resend cooldown. The signed-in counterpart is UserService.RequestReauthCode; LOGIN and REAUTH codes are not interchangeable. Permissions required: None |

 



<a name="v1_cel_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/cel_service.proto



<a name="bytebase-v1-BatchDeparseRequest"></a>

### BatchDeparseRequest
Request message for batch deparsing CEL expressions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| expressions | [google.api.expr.v1alpha1.Expr](#google-api-expr-v1alpha1-Expr) | repeated | The CEL expression ASTs to deparse. |






<a name="bytebase-v1-BatchDeparseResponse"></a>

### BatchDeparseResponse
Response message for batch deparsing CEL expressions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| expressions | [string](#string) | repeated | The deparsed CEL expressions as strings. |






<a name="bytebase-v1-BatchParseRequest"></a>

### BatchParseRequest
Request message for batch parsing CEL expressions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| expressions | [string](#string) | repeated | The CEL expression strings to parse. |






<a name="bytebase-v1-BatchParseResponse"></a>

### BatchParseResponse
Response message for batch parsing CEL expressions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| expressions | [google.api.expr.v1alpha1.Expr](#google-api-expr-v1alpha1-Expr) | repeated | The parsed CEL expressions as AST. |





 

 

 


<a name="bytebase-v1-CelService"></a>

### CelService
CelService manages CEL (Common Expression Language) parsing and formatting operations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| BatchParse | [BatchParseRequest](#bytebase-v1-BatchParseRequest) | [BatchParseResponse](#bytebase-v1-BatchParseResponse) | Parses multiple CEL expression strings into AST representations. Permissions required: None |
| BatchDeparse | [BatchDeparseRequest](#bytebase-v1-BatchDeparseRequest) | [BatchDeparseResponse](#bytebase-v1-BatchDeparseResponse) | Converts multiple CEL AST representations back into expression strings. Permissions required: None |

 



<a name="v1_changelog_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/changelog_service.proto



<a name="bytebase-v1-Changelog"></a>

### Changelog



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: instances/{instance}/databases/{database}/changelogs/{changelog} or projects/{project}/instances/{instance}/databases/{database}/changelogs/{changelog} |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| status | [Changelog.Status](#bytebase-v1-Changelog-Status) |  |  |
| schema | [string](#string) |  |  |
| schema_size | [int64](#int64) |  |  |
| task_run | [string](#string) |  | Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |
| plan_title | [string](#string) |  | The title of the plan associated with this changelog&#39;s task run. This field is populated by deriving the plan from task_run for display purposes. |






<a name="bytebase-v1-GetChangelogRequest"></a>

### GetChangelogRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the changelog to retrieve. Format: instances/{instance}/databases/{database}/changelogs/{changelog} or projects/{project}/instances/{instance}/databases/{database}/changelogs/{changelog} |
| view | [ChangelogView](#bytebase-v1-ChangelogView) |  |  |






<a name="bytebase-v1-ListChangelogsRequest"></a>

### ListChangelogsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent of the changelogs. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| page_size | [int32](#int32) |  | The maximum number of changelogs to return. The service may return fewer than this value. If unspecified, at most 10 changelogs will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from the previous call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided must match the call that provided the page token. |
| view | [ChangelogView](#bytebase-v1-ChangelogView) |  |  |
| filter | [string](#string) |  | Filter is used to filter changelogs returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - status: the changelog status, support &#34;==&#34; operation. check Changelog.Status for available values. - has_schema_snapshot: filters to changelogs with a schema snapshot; only &#34;has_schema_snapshot == true&#34; is supported. - create_time: the changelog create time in RFC 3339 format, supports &#34;&gt;=&#34;, &#34;&lt;=&#34;, or &#34;&lt;&#34; operator.

Example: status == &#34;DONE&#34; status == &#34;FAILED&#34; has_schema_snapshot == true &amp;&amp; create_time &lt; &#34;2024-01-02T00:00:00Z&#34; |






<a name="bytebase-v1-ListChangelogsResponse"></a>

### ListChangelogsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| changelogs | [Changelog](#bytebase-v1-Changelog) | repeated | The list of changelogs. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |





 


<a name="bytebase-v1-Changelog-Status"></a>

### Changelog.Status


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 |  |
| PENDING | 1 |  |
| DONE | 2 |  |
| FAILED | 3 |  |



<a name="bytebase-v1-ChangelogView"></a>

### ChangelogView


| Name | Number | Description |
| ---- | ------ | ----------- |
| CHANGELOG_VIEW_UNSPECIFIED | 0 | The default / unset value. The API will default to the BASIC view. |
| CHANGELOG_VIEW_BASIC | 1 |  |
| CHANGELOG_VIEW_FULL | 2 |  |


 

 


<a name="bytebase-v1-ChangelogService"></a>

### ChangelogService
ChangelogService manages database migration history.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListChangelogs | [ListChangelogsRequest](#bytebase-v1-ListChangelogsRequest) | [ListChangelogsResponse](#bytebase-v1-ListChangelogsResponse) | Lists migration history for a database. Permissions required: bb.changelogs.list |
| GetChangelog | [GetChangelogRequest](#bytebase-v1-GetChangelogRequest) | [Changelog](#bytebase-v1-Changelog) | Retrieves a specific changelog entry. Permissions required: bb.changelogs.get |

 



<a name="v1_database_catalog_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/database_catalog_service.proto



<a name="bytebase-v1-ColumnCatalog"></a>

### ColumnCatalog
Column metadata within a table.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The column name. |
| semantic_type | [string](#string) |  | The semantic type describing the data purpose. |
| classification | [string](#string) |  | The data classification level for this column. |
| object_schema | [ObjectSchema](#bytebase-v1-ObjectSchema) | optional | Object schema for complex column types like JSON. |






<a name="bytebase-v1-DatabaseCatalog"></a>

### DatabaseCatalog
Catalog metadata for a database including schemas, tables, and columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database catalog. Format: instances/{instance}/databases/{database}/catalog or projects/{project}/instances/{instance}/databases/{database}/catalog |
| schemas | [SchemaCatalog](#bytebase-v1-SchemaCatalog) | repeated | The schemas in the database. |






<a name="bytebase-v1-GetDatabaseCatalogRequest"></a>

### GetDatabaseCatalogRequest
Request message for getting a database catalog.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database catalog to retrieve. Format: instances/{instance}/databases/{database}/catalog or projects/{project}/instances/{instance}/databases/{database}/catalog |






<a name="bytebase-v1-ObjectSchema"></a>

### ObjectSchema
Schema definition for object-type columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [ObjectSchema.Type](#bytebase-v1-ObjectSchema-Type) |  | The data type of this object. |
| struct_kind | [ObjectSchema.StructKind](#bytebase-v1-ObjectSchema-StructKind) |  | Struct schema. |
| array_kind | [ObjectSchema.ArrayKind](#bytebase-v1-ObjectSchema-ArrayKind) |  | Array schema. |
| semantic_type | [string](#string) |  | The semantic type of this object. |






<a name="bytebase-v1-ObjectSchema-ArrayKind"></a>

### ObjectSchema.ArrayKind
Array type with element schema.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [ObjectSchema](#bytebase-v1-ObjectSchema) |  | The schema of array elements. |






<a name="bytebase-v1-ObjectSchema-StructKind"></a>

### ObjectSchema.StructKind
Structure type with named properties.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| properties | [ObjectSchema.StructKind.PropertiesEntry](#bytebase-v1-ObjectSchema-StructKind-PropertiesEntry) | repeated | Properties of the struct. |






<a name="bytebase-v1-ObjectSchema-StructKind-PropertiesEntry"></a>

### ObjectSchema.StructKind.PropertiesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [ObjectSchema](#bytebase-v1-ObjectSchema) |  |  |






<a name="bytebase-v1-SchemaCatalog"></a>

### SchemaCatalog
Schema metadata within a database.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The schema name. |
| tables | [TableCatalog](#bytebase-v1-TableCatalog) | repeated | The tables in the schema. |






<a name="bytebase-v1-TableCatalog"></a>

### TableCatalog
Table metadata within a schema.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The table name. |
| columns | [TableCatalog.Columns](#bytebase-v1-TableCatalog-Columns) |  | Regular table columns. |
| object_schema | [ObjectSchema](#bytebase-v1-ObjectSchema) |  | Object schema for JSON/XML columns. |






<a name="bytebase-v1-TableCatalog-Columns"></a>

### TableCatalog.Columns
Column list for regular tables.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| columns | [ColumnCatalog](#bytebase-v1-ColumnCatalog) | repeated | The columns in the table. |






<a name="bytebase-v1-UpdateDatabaseCatalogRequest"></a>

### UpdateDatabaseCatalogRequest
Request message for updating a database catalog.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| catalog | [DatabaseCatalog](#bytebase-v1-DatabaseCatalog) |  | The database catalog to update, identified by its `name` field. Format: instances/{instance}/databases/{database}/catalog or projects/{project}/instances/{instance}/databases/{database}/catalog

Replaces the whole catalog: send the complete value, since anything omitted is erased. There is no `update_mask` because `schemas` is a repeated field, and AIP-161 forbids addressing one element of one. |





 


<a name="bytebase-v1-ObjectSchema-Type"></a>

### ObjectSchema.Type
Object schema data types.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified type. |
| STRING | 1 | String type. |
| NUMBER | 2 | Number type. |
| BOOLEAN | 3 | Boolean type. |
| OBJECT | 4 | Object/struct type. |
| ARRAY | 5 | Array type. |


 

 


<a name="bytebase-v1-DatabaseCatalogService"></a>

### DatabaseCatalogService
DatabaseCatalogService manages database schema metadata and classification.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetDatabaseCatalog | [GetDatabaseCatalogRequest](#bytebase-v1-GetDatabaseCatalogRequest) | [DatabaseCatalog](#bytebase-v1-DatabaseCatalog) | Gets the catalog metadata for a database. Permissions required: bb.databaseCatalogs.get |
| UpdateDatabaseCatalog | [UpdateDatabaseCatalogRequest](#bytebase-v1-UpdateDatabaseCatalogRequest) | [DatabaseCatalog](#bytebase-v1-DatabaseCatalog) | Updates catalog metadata such as classifications and semantic types. Permissions required: bb.databaseCatalogs.update |

 



<a name="v1_database_group_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/database_group_service.proto



<a name="bytebase-v1-CreateDatabaseGroupRequest"></a>

### CreateDatabaseGroupRequest
Request message for creating a database group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource where this database group will be created. Format: projects/{project} |
| database_group | [DatabaseGroup](#bytebase-v1-DatabaseGroup) |  | The database group to create. |
| database_group_id | [string](#string) |  | The ID to use for the database group, which will become the final component of the database group&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z][0-9]-/. |
| validate_only | [bool](#bool) |  | If set, validate the create request and preview the full database group response, but do not actually create it. |






<a name="bytebase-v1-DatabaseGroup"></a>

### DatabaseGroup
A group of databases matched by expressions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database group. Format: projects/{project}/databaseGroups/{databaseGroup} |
| title | [string](#string) |  | The short name used in actual databases specified by users. |
| database_expr | [google.type.Expr](#google-type-Expr) |  | The condition that is associated with this database group. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Support variables: resource.environment_id: the environment resource id. Support &#34;==&#34;, &#34;!=&#34;, &#34;in [XX]&#34;, &#34;!(in [xx])&#34; operations. resource.instance_id: the instance resource id. Support &#34;==&#34;, &#34;!=&#34;, &#34;in [XX]&#34;, &#34;!(in [xx])&#34;, &#34;contains&#34;, &#34;matches&#34;, &#34;startsWith&#34;, &#34;endsWith&#34; operations. resource.database_name: the database name. Support &#34;==&#34;, &#34;!=&#34;, &#34;in [XX]&#34;, &#34;!(in [xx])&#34;, &#34;contains&#34;, &#34;matches&#34;, &#34;startsWith&#34;, &#34;endsWith&#34; operations. resource.database_labels: the database labels. Support map access operations. All variables should join with &#34;&amp;&amp;&#34; condition.

For example: resource.environment_id == &#34;test&#34; &amp;&amp; resource.database_name.startsWith(&#34;sample_&#34;) resource.database_labels[&#34;tenant&#34;] == &#34;tenant1&#34; |
| matched_databases | [DatabaseGroup.Database](#bytebase-v1-DatabaseGroup-Database) | repeated | The list of databases that match the database group condition. |






<a name="bytebase-v1-DatabaseGroup-Database"></a>

### DatabaseGroup.Database
A database within a database group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the database. Format: instances/{instance}/databases/{database} |






<a name="bytebase-v1-DeleteDatabaseGroupRequest"></a>

### DeleteDatabaseGroupRequest
Request message for deleting a database group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database group to delete. Format: projects/{project}/databaseGroups/{databaseGroup} |






<a name="bytebase-v1-GetDatabaseGroupRequest"></a>

### GetDatabaseGroupRequest
Request message for getting a database group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database group to retrieve. Format: projects/{project}/databaseGroups/{databaseGroup} |
| view | [DatabaseGroupView](#bytebase-v1-DatabaseGroupView) |  | The view to return. Defaults to DATABASE_GROUP_VIEW_BASIC. |






<a name="bytebase-v1-ListDatabaseGroupsRequest"></a>

### ListDatabaseGroupsRequest
Request message for listing database groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource whose database groups are to be listed. Format: projects/{project} |
| view | [DatabaseGroupView](#bytebase-v1-DatabaseGroupView) |  | The view to return. Defaults to DATABASE_GROUP_VIEW_BASIC. |






<a name="bytebase-v1-ListDatabaseGroupsResponse"></a>

### ListDatabaseGroupsResponse
Response message for listing database groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| database_groups | [DatabaseGroup](#bytebase-v1-DatabaseGroup) | repeated | The database groups from the specified request. |






<a name="bytebase-v1-UpdateDatabaseGroupRequest"></a>

### UpdateDatabaseGroupRequest
Request message for updating a database group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| database_group | [DatabaseGroup](#bytebase-v1-DatabaseGroup) |  | The database group to update.

The database group&#39;s `name` field is used to identify the database group to update. Format: projects/{project}/databaseGroups/{databaseGroup} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the database group is not found, a new database group will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-DatabaseGroupView"></a>

### DatabaseGroupView
View options for database group responses.

| Name | Number | Description |
| ---- | ------ | ----------- |
| DATABASE_GROUP_VIEW_UNSPECIFIED | 0 | The default / unset value. The API will default to the BASIC view. |
| DATABASE_GROUP_VIEW_BASIC | 1 | Include basic information about the database group, but exclude the list of matched databases and unmatched databases. |
| DATABASE_GROUP_VIEW_FULL | 2 | Include everything. |


 

 


<a name="bytebase-v1-DatabaseGroupService"></a>

### DatabaseGroupService
DatabaseGroupService manages database groups for organizing databases by criteria.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListDatabaseGroups | [ListDatabaseGroupsRequest](#bytebase-v1-ListDatabaseGroupsRequest) | [ListDatabaseGroupsResponse](#bytebase-v1-ListDatabaseGroupsResponse) | Lists database groups in a project. Permissions required: bb.databaseGroups.list |
| GetDatabaseGroup | [GetDatabaseGroupRequest](#bytebase-v1-GetDatabaseGroupRequest) | [DatabaseGroup](#bytebase-v1-DatabaseGroup) | Gets a database group by name. Permissions required: bb.databaseGroups.get |
| CreateDatabaseGroup | [CreateDatabaseGroupRequest](#bytebase-v1-CreateDatabaseGroupRequest) | [DatabaseGroup](#bytebase-v1-DatabaseGroup) | Creates a new database group. Permissions required: bb.databaseGroups.create |
| UpdateDatabaseGroup | [UpdateDatabaseGroupRequest](#bytebase-v1-UpdateDatabaseGroupRequest) | [DatabaseGroup](#bytebase-v1-DatabaseGroup) | Updates a database group. Permissions required: bb.databaseGroups.update When allow_missing=true, also requires: bb.databaseGroups.create |
| DeleteDatabaseGroup | [DeleteDatabaseGroupRequest](#bytebase-v1-DeleteDatabaseGroupRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a database group. Permissions required: bb.databaseGroups.delete |

 



<a name="v1_instance_role_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/instance_role_service.proto



<a name="bytebase-v1-InstanceRole"></a>

### InstanceRole
InstanceRole is the API message for instance role.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the role. Format: instances/{instance}/roles/{role} or projects/{project}/instances/{instance}/roles/{role} The role name is the unique name for the role. |
| role_name | [string](#string) |  | The role name. It&#39;s unique within the instance. |
| password | [string](#string) | optional | The role password. |
| connection_limit | [int32](#int32) | optional | The connection count limit for this role. |
| valid_until | [string](#string) | optional | The expiration for the role&#39;s password. |
| attribute | [string](#string) | optional | The role attribute. For PostgreSQL, it contains super_user, no_inherit, create_role, create_db, can_login, replication, and bypass_rls. Docs: https://www.postgresql.org/docs/current/role-attributes.html For MySQL, it&#39;s the global privileges as GRANT statements, which means it only contains &#34;GRANT ... ON *.* TO ...&#34;. Docs: https://dev.mysql.com/doc/refman/8.0/en/grant.html |






<a name="bytebase-v1-ListInstanceRolesRequest"></a>

### ListInstanceRolesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of roles. Format: instances/{instance} or projects/{project}/instances/{instance} |
| page_size | [int32](#int32) |  | Not used. The maximum number of roles to return. The service may return fewer than this value. If unspecified, at most 10 roles will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | Not used. A page token, received from a previous `ListInstanceRoles` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListInstanceRoles` must match the call that provided the page token. |
| refresh | [bool](#bool) |  | Refresh will refresh and return the latest data. |






<a name="bytebase-v1-ListInstanceRolesResponse"></a>

### ListInstanceRolesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| roles | [InstanceRole](#bytebase-v1-InstanceRole) | repeated | The roles from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |





 

 

 


<a name="bytebase-v1-InstanceRoleService"></a>

### InstanceRoleService
InstanceRoleService manages database roles within instances.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListInstanceRoles | [ListInstanceRolesRequest](#bytebase-v1-ListInstanceRolesRequest) | [ListInstanceRolesResponse](#bytebase-v1-ListInstanceRolesResponse) | Lists all database roles in an instance. Permissions required: bb.instanceRoles.list |

 



<a name="v1_instance_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/instance_service.proto



<a name="bytebase-v1-AddDataSourceRequest"></a>

### AddDataSourceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to add a data source to. Format: instances/{instance} or projects/{project}/instances/{instance} |
| data_source | [DataSource](#bytebase-v1-DataSource) |  | Identified by data source ID. Only READ_ONLY data source can be added. |
| validate_only | [bool](#bool) |  | Validate only also tests the data source connection. |






<a name="bytebase-v1-BatchSyncInstancesRequest"></a>

### BatchSyncInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) | optional | The parent, which owns this collection of instances. Format: projects/{project}. If omitted, all targets must be workspace instances; otherwise, every target must belong to this project collection. |
| requests | [SyncInstanceRequest](#bytebase-v1-SyncInstanceRequest) | repeated | The request message specifying the instances to sync. A maximum of 1000 instances can be synced in a batch. |






<a name="bytebase-v1-BatchSyncInstancesResponse"></a>

### BatchSyncInstancesResponse







<a name="bytebase-v1-BatchUpdateInstancesRequest"></a>

### BatchUpdateInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) | optional | The parent, which owns this collection of instances. Format: projects/{project}. If omitted, all targets must be workspace instances; otherwise, every target must belong to this project collection. |
| requests | [UpdateInstanceRequest](#bytebase-v1-UpdateInstanceRequest) | repeated | The request message specifying the resources to update. |






<a name="bytebase-v1-BatchUpdateInstancesResponse"></a>

### BatchUpdateInstancesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instances | [Instance](#bytebase-v1-Instance) | repeated |  |






<a name="bytebase-v1-CreateInstanceRequest"></a>

### CreateInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) | optional | The parent, which owns this collection of instances. Format: projects/{project}. If omitted, the instance is created in the workspace collection. |
| instance | [Instance](#bytebase-v1-Instance) |  | The instance to create. |
| instance_id | [string](#string) |  | The ID to use for the instance, which will become the final component of the instance&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z][0-9]-/. |
| validate_only | [bool](#bool) |  | Validate only also tests the data source connection. |






<a name="bytebase-v1-DataSource"></a>

### DataSource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | The unique identifier for this data source. |
| type | [DataSourceType](#bytebase-v1-DataSourceType) |  | The type of data source (ADMIN or READ_ONLY). |
| username | [string](#string) |  | The username for database authentication. |
| password | [string](#string) |  | The password for database authentication. |
| use_ssl | [bool](#bool) |  | Use SSL to connect to the data source. By default, we use system default SSL configuration. |
| ssl_ca | [string](#string) |  | The SSL certificate authority certificate. |
| ssl_cert | [string](#string) |  | The SSL client certificate. |
| ssl_key | [string](#string) |  | The SSL client private key. |
| ssl_ca_path | [string](#string) |  | The local filesystem path to the SSL certificate authority certificate. |
| ssl_cert_path | [string](#string) |  | The local filesystem path to the SSL client certificate. |
| ssl_key_path | [string](#string) |  | The local filesystem path to the SSL client private key. |
| ssl_ca_set | [bool](#bool) |  | Whether an SSL certificate authority certificate has been configured. |
| ssl_cert_set | [bool](#bool) |  | Whether an SSL client certificate has been configured. |
| ssl_key_set | [bool](#bool) |  | Whether an SSL client private key has been configured. |
| ssl_ca_path_set | [bool](#bool) |  | Whether an SSL certificate authority path has been configured. |
| ssl_cert_path_set | [bool](#bool) |  | Whether an SSL client certificate path has been configured. |
| ssl_key_path_set | [bool](#bool) |  | Whether an SSL client private key path has been configured. |
| verify_tls_certificate | [bool](#bool) |  | verify_tls_certificate enables TLS certificate verification for SSL connections. Default is false (no verification) for backward compatibility. Set to true for secure connections (recommended for production). Only set to false for development or when certificates cannot be properly validated (e.g., self-signed certs, VPN environments). |
| host | [string](#string) |  | The hostname or IP address of the database server. |
| port | [string](#string) |  | The port number of the database server. |
| database | [string](#string) |  | The name of the database to connect to. |
| srv | [bool](#bool) |  | srv, authentication_database and replica_set are used for MongoDB. srv is a boolean flag that indicates whether the host is a DNS SRV record. |
| authentication_database | [string](#string) |  | authentication_database is the database name to authenticate against, which stores the user credentials. |
| replica_set | [string](#string) |  | replica_set is used for MongoDB replica set. |
| sid | [string](#string) |  | sid and service_name are used for Oracle. |
| service_name | [string](#string) |  |  |
| ssh_host | [string](#string) |  | Connection over SSH. The hostname of the SSH server agent. Required. |
| ssh_port | [string](#string) |  | The port of the SSH server agent. It&#39;s 22 typically. Required. |
| ssh_user | [string](#string) |  | The user to login the server. Required. |
| ssh_password | [string](#string) |  | The password to login the server. If it&#39;s empty string, no password is required. |
| ssh_private_key | [string](#string) |  | The private key to login the server. If it&#39;s empty string, we will use the system default private key from os.Getenv(&#34;SSH_AUTH_SOCK&#34;). |
| authentication_private_key | [string](#string) |  | PKCS#8 private key in PEM format. If it&#39;s empty string, no private key is required. Used for authentication when connecting to the data source. |
| authentication_private_key_passphrase | [string](#string) |  | Passphrase for the encrypted PKCS#8 private key. Only used when the private key is encrypted. |
| external_secret | [DataSourceExternalSecret](#bytebase-v1-DataSourceExternalSecret) |  |  |
| authentication_type | [DataSource.AuthenticationType](#bytebase-v1-DataSource-AuthenticationType) |  |  |
| cloud_sql_ip_type | [DataSource.CloudSQLIPType](#bytebase-v1-DataSource-CloudSQLIPType) |  | cloud_sql_ip_type selects the Cloud SQL IP type for Google Cloud SQL IAM connections. CLOUD_SQL_IP_TYPE_UNSPECIFIED is treated as PUBLIC for backward compatibility. |
| azure_credential | [DataSource.AzureCredential](#bytebase-v1-DataSource-AzureCredential) |  |  |
| aws_credential | [DataSource.AWSCredential](#bytebase-v1-DataSource-AWSCredential) |  |  |
| gcp_credential | [DataSource.GCPCredential](#bytebase-v1-DataSource-GCPCredential) |  |  |
| sasl_config | [SASLConfig](#bytebase-v1-SASLConfig) |  |  |
| additional_addresses | [DataSource.Address](#bytebase-v1-DataSource-Address) | repeated | additional_addresses is used for MongoDB replica set. |
| direct_connection | [bool](#bool) |  | direct_connection is used for MongoDB to dispatch all the operations to the node specified in the connection string. |
| region | [string](#string) |  | region is the location of where the DB is, works for AWS RDS. For example, us-east-1. |
| warehouse_id | [string](#string) |  | warehouse_id is used by Databricks. |
| master_name | [string](#string) |  | master_name is the master name used by connecting redis-master via redis sentinel. |
| master_username | [string](#string) |  | master_username and master_password are master credentials used by redis sentinel mode. |
| master_password | [string](#string) |  |  |
| redis_type | [DataSource.RedisType](#bytebase-v1-DataSource-RedisType) |  |  |
| extra_connection_parameters | [DataSource.ExtraConnectionParametersEntry](#bytebase-v1-DataSource-ExtraConnectionParametersEntry) | repeated | Extra connection parameters for the database connection. For PostgreSQL HA, this can be used to set target_session_attrs=read-write |
| project_id | [string](#string) |  | project_id and instance_id are the GCP resource identifiers. project_id is used by Spanner and BigQuery; instance_id is used by Spanner. For these engines, host and port optionally override the default Google API endpoint (e.g. a Private Service Connect endpoint like spanner-nonprod.p.googleapis.com). |
| instance_id | [string](#string) |  |  |






<a name="bytebase-v1-DataSource-AWSCredential"></a>

### DataSource.AWSCredential



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| access_key_id | [string](#string) |  |  |
| secret_access_key | [string](#string) |  |  |
| session_token | [string](#string) |  |  |
| role_arn | [string](#string) |  | ARN of IAM role to assume for cross-account access. See: https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_use.html |
| external_id | [string](#string) |  | Optional external ID for additional security when assuming role. See: https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_create_for-user_externalid.html |






<a name="bytebase-v1-DataSource-Address"></a>

### DataSource.Address



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| host | [string](#string) |  |  |
| port | [string](#string) |  |  |






<a name="bytebase-v1-DataSource-AzureCredential"></a>

### DataSource.AzureCredential



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tenant_id | [string](#string) |  |  |
| client_id | [string](#string) |  |  |
| client_secret | [string](#string) |  |  |






<a name="bytebase-v1-DataSource-ExtraConnectionParametersEntry"></a>

### DataSource.ExtraConnectionParametersEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-DataSource-GCPCredential"></a>

### DataSource.GCPCredential



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) |  |  |






<a name="bytebase-v1-DataSourceExternalSecret"></a>

### DataSourceExternalSecret



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| secret_type | [DataSourceExternalSecret.SecretType](#bytebase-v1-DataSourceExternalSecret-SecretType) |  | The type of external secret store. |
| url | [string](#string) |  | The URL of the external secret store. |
| auth_type | [DataSourceExternalSecret.AuthType](#bytebase-v1-DataSourceExternalSecret-AuthType) |  | The authentication method for accessing the secret store. |
| app_role | [DataSourceExternalSecret.AppRoleAuthOption](#bytebase-v1-DataSourceExternalSecret-AppRoleAuthOption) |  | AppRole authentication configuration. |
| token | [string](#string) |  | Token for direct authentication. Interpreted according to token_type: the literal token (PLAIN), an environment variable name (ENVIRONMENT), or a file path (FILE). |
| token_type | [DataSourceExternalSecret.TokenType](#bytebase-v1-DataSourceExternalSecret-TokenType) |  | How to interpret the token field when auth_type is TOKEN. |
| engine_name | [string](#string) |  | engine name is the name for secret engine. |
| secret_name | [string](#string) |  | the secret name in the engine to store the password. |
| password_key_name | [string](#string) |  | the key name for the password. |
| skip_vault_tls_verification | [bool](#bool) |  | TLS configuration for connecting to Vault server. These fields are separate from the database TLS configuration in DataSource. skip_vault_tls_verification disables TLS certificate verification for Vault connections. Default is false (verification enabled) for security. Only set to true for development or when certificates cannot be properly validated. |
| vault_ssl_ca | [string](#string) |  | CA certificate for Vault server verification. |
| vault_ssl_cert | [string](#string) |  | Client certificate for mutual TLS authentication with Vault. |
| vault_ssl_key | [string](#string) |  | Client private key for mutual TLS authentication with Vault. |






<a name="bytebase-v1-DataSourceExternalSecret-AppRoleAuthOption"></a>

### DataSourceExternalSecret.AppRoleAuthOption



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role_id | [string](#string) |  | The role ID for Vault AppRole authentication. |
| secret_id | [string](#string) |  | the secret id for the role without ttl. |
| type | [DataSourceExternalSecret.AppRoleAuthOption.SecretType](#bytebase-v1-DataSourceExternalSecret-AppRoleAuthOption-SecretType) |  | The type of secret for AppRole authentication. |
| mount_path | [string](#string) |  | The path where the approle auth method is mounted. |






<a name="bytebase-v1-DeleteInstanceRequest"></a>

### DeleteInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to delete. Format: instances/{instance} or projects/{project}/instances/{instance} |
| force | [bool](#bool) |  | If set to true, a workspace instance&#39;s databases are moved to the default project before the instance is soft-deleted. Project instances reject this option because their databases must remain in the owning project. |
| purge | [bool](#bool) |  | If set to true, permanently purge the soft-deleted instance and all related resources. This operation is irreversible. Following AIP-165, this should only be used for administrative cleanup of old soft-deleted instances. The instance must already be soft-deleted for this to work. |






<a name="bytebase-v1-DiscoverNeonBranchesRequest"></a>

### DiscoverNeonBranchesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) | optional | The parent, which owns this collection of instances. Format: projects/{project}. If omitted, branches are discovered for the workspace collection. |
| api_key | [string](#string) |  | Used only during this request and never persisted. |
| project_id | [string](#string) |  | Neon project filter. Required for project-scoped Neon keys. |
| page_size | [int32](#int32) |  | Defaults to 50. Values above 100 are capped; negative values are invalid. |
| page_token | [string](#string) |  | Opaque continuation token containing no credentials. The destination and project filter must match the original request; page size may change. |






<a name="bytebase-v1-DiscoverNeonBranchesResponse"></a>

### DiscoverNeonBranchesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| branches | [NeonBranch](#bytebase-v1-NeonBranch) | repeated |  |
| next_page_token | [string](#string) |  | Only an empty token indicates completion; a page may contain zero branches. |
| failures | [NeonProjectDiscoveryFailure](#bytebase-v1-NeonProjectDiscoveryFailure) | repeated | Projects that could not be enumerated must not be interpreted as empty. |






<a name="bytebase-v1-GetInstanceRequest"></a>

### GetInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to retrieve. Format: instances/{instance} or projects/{project}/instances/{instance} |






<a name="bytebase-v1-ImportInstancesRequest"></a>

### ImportInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) | optional | The parent, which owns this collection of instances. Format: projects/{project}. If omitted, every entry is created in the workspace collection; otherwise, every entry is created in this project collection. |
| neon_credential | [NeonCredential](#bytebase-v1-NeonCredential) |  |  |
| imports | [InstanceImport](#bytebase-v1-InstanceImport) | repeated | Between 1 and 20 entries. Every entry&#39;s source must belong to the credential. Duplicate target IDs or sources are rejected before any creation. Successful entries are not rolled back. |






<a name="bytebase-v1-ImportInstancesResponse"></a>

### ImportInstancesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [InstanceImportResult](#bytebase-v1-InstanceImportResult) | repeated | Exactly one result per entry, in request order. |






<a name="bytebase-v1-Instance"></a>

### Instance



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} or projects/{project}/instances/{instance} |
| state | [State](#bytebase-v1-State) |  | The lifecycle state of the instance. |
| title | [string](#string) |  | The display title of the instance. |
| engine | [Engine](#bytebase-v1-Engine) |  | The database engine type. |
| engine_version | [string](#string) |  | The version of the database engine. |
| external_link | [string](#string) |  | External URL to the database instance console. |
| data_sources | [DataSource](#bytebase-v1-DataSource) | repeated | Data source configurations for connecting to the instance. |
| environment | [string](#string) | optional | The environment resource. Format: environments/prod where prod is the environment resource ID. |
| roles | [InstanceRole](#bytebase-v1-InstanceRole) | repeated | Database roles available in this instance. |
| sync_interval | [google.protobuf.Duration](#google-protobuf-Duration) |  | How often the instance is synced. |
| sync_databases | [SyncDatabases](#bytebase-v1-SyncDatabases) |  | Enable sync for following databases. Not set means sync all schemas &amp; databases. |
| last_sync_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last time the instance was synced. |
| labels | [Instance.LabelsEntry](#bytebase-v1-Instance-LabelsEntry) | repeated | Labels are key-value pairs that can be attached to the instance. For example, { &#34;org_group&#34;: &#34;infrastructure&#34;, &#34;environment&#34;: &#34;production&#34; } |
| vendor | [Vendor](#bytebase-v1-Vendor) |  | Database service variant. Unspecified retains generic connection behavior. |






<a name="bytebase-v1-Instance-LabelsEntry"></a>

### Instance.LabelsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-InstanceImport"></a>

### InstanceImport



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance_id | [string](#string) |  | Bytebase instance resource ID. Uniqueness does not provide idempotency. |
| instance | [Instance](#bytebase-v1-Instance) |  | The instance to register, with the same meaning as in CreateInstance. The source determines engine, vendor, and data_sources, which must be unset. |
| username | [string](#string) |  | Existing database user for the instance&#39;s ADMIN data source. The server derives the host and port from the source. |
| connection_database | [string](#string) |  | Initial connection target, independent of instance.sync_databases. |
| password | [string](#string) | optional | Omit to let the vendor supply the password. A supplied empty value is invalid. |
| neon_branch | [NeonBranchSource](#bytebase-v1-NeonBranchSource) |  |  |






<a name="bytebase-v1-InstanceImportFailure"></a>

### InstanceImportFailure



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [google.rpc.Status](#google-rpc-Status) |  |  |
| creation_outcome | [InstanceImportFailure.CreationOutcome](#bytebase-v1-InstanceImportFailure-CreationOutcome) |  | Always populated. Unknown outcomes must be reconciled before retrying. |






<a name="bytebase-v1-InstanceImportResult"></a>

### InstanceImportResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| imported | [Instance](#bytebase-v1-Instance) |  | Confirms registration, not synchronization. |
| failure | [InstanceImportFailure](#bytebase-v1-InstanceImportFailure) |  |  |






<a name="bytebase-v1-InstanceResource"></a>

### InstanceResource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  | The display title of the instance. |
| engine | [Engine](#bytebase-v1-Engine) |  | The database engine type. |
| engine_version | [string](#string) |  | The version of the database engine. |
| data_sources | [DataSource](#bytebase-v1-DataSource) | repeated | Data source configurations for the instance. |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} or projects/{project}/instances/{instance} |
| environment | [string](#string) | optional | The environment resource. Format: environments/prod where prod is the environment resource ID. |






<a name="bytebase-v1-KerberosConfig"></a>

### KerberosConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| primary | [string](#string) |  | The primary component of the Kerberos principal. |
| instance | [string](#string) |  | The instance component of the Kerberos principal. |
| realm | [string](#string) |  | The Kerberos realm. |
| keytab | [bytes](#bytes) |  | The keytab file contents for authentication. |
| kdc_host | [string](#string) |  | The hostname of the Key Distribution Center (KDC). |
| kdc_port | [string](#string) |  | The port of the Key Distribution Center (KDC). |
| kdc_transport_protocol | [string](#string) |  | The transport protocol for KDC communication (tcp or udp). |






<a name="bytebase-v1-ListInstanceDatabaseRequest"></a>

### ListInstanceDatabaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} or projects/{project}/instances/{instance} |
| instance | [Instance](#bytebase-v1-Instance) | optional | The target instance. We need to set this field if the target instance is not created yet. |






<a name="bytebase-v1-ListInstanceDatabaseResponse"></a>

### ListInstanceDatabaseResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [string](#string) | repeated | All database name list in the instance. |






<a name="bytebase-v1-ListInstancesRequest"></a>

### ListInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) | optional | The parent, which owns this collection of instances. Format: projects/{project}. If omitted, only workspace instances are returned. Wildcard project parents are not supported. When set, the `project` filter must be omitted or match this parent. |
| page_size | [int32](#int32) |  | The maximum number of instances to return. The service may return fewer than this value. If unspecified, at most 10 instances will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListInstances` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListInstances` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted instances if specified. |
| filter | [string](#string) |  | Filter the instance. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - name: the instance name, support &#34;==&#34; and &#34;.contains()&#34; operator. - resource_id: the instance id, support &#34;==&#34; and &#34;.contains()&#34; operator. - environment: the environment full name in &#34;environments/{id}&#34; format, support &#34;==&#34; operator. - state: the instance state, check State enum for values, support &#34;==&#34; operator. - engine: the instance engine, check Engine enum for values. Support &#34;==&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operator. - host: the instance host, support &#34;==&#34; and &#34;.contains()&#34; operator. - port: the instance port, support &#34;==&#34; and &#34;.contains()&#34; operator. - project: the project full name in &#34;projects/{id}&#34; format, support &#34;==&#34; operator. - labels.{key}: the instance label, support &#34;==&#34; and &#34;in&#34; operators.

For example: name == &#34;sample instance&#34; name.contains(&#34;sample&#34;) resource_id == &#34;sample-instance&#34; resource_id.contains(&#34;sample&#34;) state == &#34;DELETED&#34; environment == &#34;environments/test&#34; environment == &#34;&#34; (find instances which environment is not set) engine == &#34;MYSQL&#34; engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;] !(engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;]) host == &#34;127.0.0.1&#34; host.contains(&#34;127.0&#34;) port == &#34;54321&#34; port.contains(&#34;543&#34;) labels.org_group == &#34;infrastructure&#34; labels.environment in [&#34;prod&#34;, &#34;production&#34;] project == &#34;projects/sample-project&#34; You can combine filter conditions like: name.contains(&#34;sample&#34;) &amp;&amp; environment == &#34;environments/test&#34; host == &#34;127.0.0.1&#34; &amp;&amp; port == &#34;54321&#34; |
| order_by | [string](#string) |  | The order by of instances. Support title, environment. The default sorting order is ascending. For example: - order_by = &#34;title&#34; - order_by = &#34;title desc&#34; - order_by = &#34;title desc, environment asc&#34; |






<a name="bytebase-v1-ListInstancesResponse"></a>

### ListInstancesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instances | [Instance](#bytebase-v1-Instance) | repeated | The instances from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-NeonBranch"></a>

### NeonBranch



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project_id | [string](#string) |  |  |
| project_title | [string](#string) |  |  |
| branch_id | [string](#string) |  |  |
| branch_title | [string](#string) |  |  |
| databases | [NeonDatabase](#bytebase-v1-NeonDatabase) | repeated |  |
| roles | [string](#string) | repeated |  |
| discovery_error | [google.rpc.Status](#google-rpc-Status) |  | Absent when inspection succeeded and a direct read-write endpoint exists. Successful discovery does not establish database access or privileges. |






<a name="bytebase-v1-NeonBranchSource"></a>

### NeonBranchSource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project_id | [string](#string) |  |  |
| branch_id | [string](#string) |  |  |






<a name="bytebase-v1-NeonCredential"></a>

### NeonCredential



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| api_key | [string](#string) |  |  |






<a name="bytebase-v1-NeonDatabase"></a>

### NeonDatabase



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| owner | [string](#string) |  |  |






<a name="bytebase-v1-NeonProjectDiscoveryFailure"></a>

### NeonProjectDiscoveryFailure



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project_id | [string](#string) |  |  |
| status | [google.rpc.Status](#google-rpc-Status) |  |  |






<a name="bytebase-v1-PrepareSampleProjectInstanceRequest"></a>

### PrepareSampleProjectInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The project that owns the sample instance. Format: projects/{project} |






<a name="bytebase-v1-RemoveDataSourceRequest"></a>

### RemoveDataSourceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to remove a data source from. Format: instances/{instance} or projects/{project}/instances/{instance} |
| data_source | [DataSource](#bytebase-v1-DataSource) |  | Identified by data source ID. Only READ_ONLY data source can be removed. |






<a name="bytebase-v1-SASLConfig"></a>

### SASLConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| krb_config | [KerberosConfig](#bytebase-v1-KerberosConfig) |  | Kerberos authentication configuration. |






<a name="bytebase-v1-SyncDatabases"></a>

### SyncDatabases



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [string](#string) | repeated |  |






<a name="bytebase-v1-SyncInstanceRequest"></a>

### SyncInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of instance. Format: instances/{instance} or projects/{project}/instances/{instance} |
| enable_full_sync | [bool](#bool) |  | When full sync is enabled, all databases in the instance will be synchronized. Otherwise, only the instance metadata (such as the database list) and any newly discovered databases will be synced. |






<a name="bytebase-v1-SyncInstanceResponse"></a>

### SyncInstanceResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [string](#string) | repeated | All database name list in the instance. |






<a name="bytebase-v1-UndeleteInstanceRequest"></a>

### UndeleteInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted instance. Format: instances/{instance} or projects/{project}/instances/{instance} |






<a name="bytebase-v1-UpdateDataSourceRequest"></a>

### UpdateDataSourceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to update a data source. Format: instances/{instance} or projects/{project}/instances/{instance} |
| data_source | [DataSource](#bytebase-v1-DataSource) |  | Identified by data source ID. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| validate_only | [bool](#bool) |  | Validate only also tests the data source connection. |
| allow_missing | [bool](#bool) |  | If set to true, and the data source is not found, a new data source will be created. In this situation, `update_mask` is ignored. |






<a name="bytebase-v1-UpdateInstanceRequest"></a>

### UpdateInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance | [Instance](#bytebase-v1-Instance) |  | The instance to update.

The instance&#39;s `name` field is used to identify the instance to update. Format: instances/{instance} or projects/{project}/instances/{instance} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the instance is not found, a new instance will be created. In this situation, `update_mask` is ignored. A project-nested name creates the instance only under its encoded active, non-default project; it never falls back to a workspace instance. |





 


<a name="bytebase-v1-DataSource-AuthenticationType"></a>

### DataSource.AuthenticationType


| Name | Number | Description |
| ---- | ------ | ----------- |
| AUTHENTICATION_UNSPECIFIED | 0 |  |
| PASSWORD | 1 |  |
| GOOGLE_CLOUD_SQL_IAM | 2 |  |
| AWS_RDS_IAM | 3 |  |
| AZURE_IAM | 4 |  |



<a name="bytebase-v1-DataSource-CloudSQLIPType"></a>

### DataSource.CloudSQLIPType
CloudSQLIPType selects which Cloud SQL IP to dial for Google Cloud SQL IAM connections.

| Name | Number | Description |
| ---- | ------ | ----------- |
| CLOUD_SQL_IP_TYPE_UNSPECIFIED | 0 |  |
| PUBLIC | 1 |  |
| PRIVATE | 2 |  |
| PSC | 3 |  |



<a name="bytebase-v1-DataSource-RedisType"></a>

### DataSource.RedisType


| Name | Number | Description |
| ---- | ------ | ----------- |
| REDIS_TYPE_UNSPECIFIED | 0 |  |
| STANDALONE | 1 |  |
| SENTINEL | 2 |  |
| CLUSTER | 3 |  |



<a name="bytebase-v1-DataSourceExternalSecret-AppRoleAuthOption-SecretType"></a>

### DataSourceExternalSecret.AppRoleAuthOption.SecretType


| Name | Number | Description |
| ---- | ------ | ----------- |
| SECRET_TYPE_UNSPECIFIED | 0 | Unspecified secret type. |
| PLAIN | 1 | Plain text secret. |
| ENVIRONMENT | 2 | Secret from environment variable. |



<a name="bytebase-v1-DataSourceExternalSecret-AuthType"></a>

### DataSourceExternalSecret.AuthType


| Name | Number | Description |
| ---- | ------ | ----------- |
| AUTH_TYPE_UNSPECIFIED | 0 | Unspecified authentication type. |
| TOKEN | 1 | ref: https://developer.hashicorp.com/vault/docs/auth/token |
| VAULT_APP_ROLE | 2 | ref: https://developer.hashicorp.com/vault/docs/auth/approle |



<a name="bytebase-v1-DataSourceExternalSecret-SecretType"></a>

### DataSourceExternalSecret.SecretType


| Name | Number | Description |
| ---- | ------ | ----------- |
| SECRET_TYPE_UNSPECIFIED | 0 | Unspecified secret type. |
| VAULT_KV_V2 | 1 | ref: https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v2 |
| AWS_SECRETS_MANAGER | 2 | ref: https://docs.aws.amazon.com/secretsmanager/latest/userguide/intro.html |
| GCP_SECRET_MANAGER | 3 | ref: https://cloud.google.com/secret-manager/docs |
| AZURE_KEY_VAULT | 4 | ref: https://learn.microsoft.com/en-us/azure/key-vault/secrets/about-secrets |



<a name="bytebase-v1-DataSourceExternalSecret-TokenType"></a>

### DataSourceExternalSecret.TokenType


| Name | Number | Description |
| ---- | ------ | ----------- |
| TOKEN_TYPE_UNSPECIFIED | 0 | Unspecified token type, treated as PLAIN for backward compatibility. |
| PLAIN | 1 | The token field holds the literal token value. |
| ENVIRONMENT | 2 | The token field holds the name of an environment variable on the Bytebase server that holds the token value. |
| FILE | 3 | The token field holds a path to a file on the Bytebase server that holds the token value. |



<a name="bytebase-v1-DataSourceType"></a>

### DataSourceType


| Name | Number | Description |
| ---- | ------ | ----------- |
| DATA_SOURCE_UNSPECIFIED | 0 | Unspecified data source type. |
| ADMIN | 1 | Admin data source with write permissions. |
| READ_ONLY | 2 | Read-only data source for query operations. |



<a name="bytebase-v1-InstanceImportFailure-CreationOutcome"></a>

### InstanceImportFailure.CreationOutcome


| Name | Number | Description |
| ---- | ------ | ----------- |
| CREATION_OUTCOME_UNSPECIFIED | 0 |  |
| NOT_CREATED | 1 |  |
| UNKNOWN | 2 |  |



<a name="bytebase-v1-Vendor"></a>

### Vendor
Database service variant, independent of engine and registration method.

| Name | Number | Description |
| ---- | ------ | ----------- |
| VENDOR_UNSPECIFIED | 0 |  |
| NEON | 1 |  |


 

 


<a name="bytebase-v1-InstanceService"></a>

### InstanceService
InstanceService manages database instances and their connections.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetInstance | [GetInstanceRequest](#bytebase-v1-GetInstanceRequest) | [Instance](#bytebase-v1-Instance) | Gets a database instance by name. Permissions required: bb.instances.get |
| ListInstances | [ListInstancesRequest](#bytebase-v1-ListInstancesRequest) | [ListInstancesResponse](#bytebase-v1-ListInstancesResponse) | Lists database instances, optionally within a project. Permissions required: bb.instances.list |
| CreateInstance | [CreateInstanceRequest](#bytebase-v1-CreateInstanceRequest) | [Instance](#bytebase-v1-Instance) | Creates a new database instance. Permissions required: bb.instances.create |
| DiscoverNeonBranches | [DiscoverNeonBranchesRequest](#bytebase-v1-DiscoverNeonBranchesRequest) | [DiscoverNeonBranchesResponse](#bytebase-v1-DiscoverNeonBranchesResponse) | Discovers each Neon project&#39;s default branch without persisting the management API key. Permissions required: bb.instances.create |
| ImportInstances | [ImportInstancesRequest](#bytebase-v1-ImportInstancesRequest) | [ImportInstancesResponse](#bytebase-v1-ImportInstancesResponse) | Registers instances resolved from a vendor&#39;s control plane. Synchronous; entries succeed or fail independently and successes are not rolled back. Registration does not wait for instance synchronization. Permissions required: bb.instances.create |
| PrepareSampleProjectInstance | [PrepareSampleProjectInstanceRequest](#bytebase-v1-PrepareSampleProjectInstanceRequest) | [Instance](#bytebase-v1-Instance) | Prepares a Sample Project Instance for a project. Permissions required: bb.instances.create |
| UpdateInstance | [UpdateInstanceRequest](#bytebase-v1-UpdateInstanceRequest) | [Instance](#bytebase-v1-Instance) | Updates a database instance. Permissions required: bb.instances.update |
| DeleteInstance | [DeleteInstanceRequest](#bytebase-v1-DeleteInstanceRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes or soft-deletes a database instance. Soft-delete requests fail with FAILED_PRECONDITION while any task run targeting the instance is pending, available, or running. Permissions required: bb.instances.delete |
| UndeleteInstance | [UndeleteInstanceRequest](#bytebase-v1-UndeleteInstanceRequest) | [Instance](#bytebase-v1-Instance) | Restores a soft-deleted database instance. Restore requests fail with FAILED_PRECONDITION while any task run targeting the instance is pending, available, or running. Permissions required: bb.instances.undelete |
| SyncInstance | [SyncInstanceRequest](#bytebase-v1-SyncInstanceRequest) | [SyncInstanceResponse](#bytebase-v1-SyncInstanceResponse) | Syncs database schemas and metadata from an instance. Permissions required: bb.instances.sync |
| ListInstanceDatabase | [ListInstanceDatabaseRequest](#bytebase-v1-ListInstanceDatabaseRequest) | [ListInstanceDatabaseResponse](#bytebase-v1-ListInstanceDatabaseResponse) | Lists all databases within an instance without creating them. Permissions required: bb.instances.get |
| BatchSyncInstances | [BatchSyncInstancesRequest](#bytebase-v1-BatchSyncInstancesRequest) | [BatchSyncInstancesResponse](#bytebase-v1-BatchSyncInstancesResponse) | Syncs multiple instances in a single request. Permissions required: bb.instances.sync |
| BatchUpdateInstances | [BatchUpdateInstancesRequest](#bytebase-v1-BatchUpdateInstancesRequest) | [BatchUpdateInstancesResponse](#bytebase-v1-BatchUpdateInstancesResponse) | Updates multiple instances in a single request. Permissions required: bb.instances.update |
| AddDataSource | [AddDataSourceRequest](#bytebase-v1-AddDataSourceRequest) | [Instance](#bytebase-v1-Instance) | Adds a read-only data source to an instance. Permissions required: bb.instances.update |
| RemoveDataSource | [RemoveDataSourceRequest](#bytebase-v1-RemoveDataSourceRequest) | [Instance](#bytebase-v1-Instance) | Removes a read-only data source from an instance. Permissions required: bb.instances.update |
| UpdateDataSource | [UpdateDataSourceRequest](#bytebase-v1-UpdateDataSourceRequest) | [Instance](#bytebase-v1-Instance) | Updates a data source configuration. Permissions required: bb.instances.update |

 



<a name="v1_database_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/database_service.proto



<a name="bytebase-v1-BatchGetDatabasesRequest"></a>

### BatchGetDatabasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource shared by all databases being retrieved. - projects/{project}: batch get databases in a project; - instances/{instance}: batch get databases in an instance; - projects/{project}/instances/{instance}: batch get databases in a project instance; Use &#34;-&#34; as wildcard to batch get databases across parent. |
| names | [string](#string) | repeated | The list of database names to retrieve. |






<a name="bytebase-v1-BatchGetDatabasesResponse"></a>

### BatchGetDatabasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [Database](#bytebase-v1-Database) | repeated | One database per requested name, in the same order as `names`. |






<a name="bytebase-v1-BatchSyncDatabasesRequest"></a>

### BatchSyncDatabasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource shared by all databases being updated. Format: instances/{instance} or projects/{project}/instances/{instance} If the operation spans parents, a dash (-) may be accepted as a wildcard. |
| names | [string](#string) | repeated | The list of database names to sync. |






<a name="bytebase-v1-BatchSyncDatabasesResponse"></a>

### BatchSyncDatabasesResponse







<a name="bytebase-v1-BatchUpdateDatabasesRequest"></a>

### BatchUpdateDatabasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource shared by all databases being updated. Format: instances/{instance} or projects/{project}/instances/{instance} If the operation spans parents, a dash (-) may be accepted as a wildcard. We only support updating the project of databases for now. |
| requests | [UpdateDatabaseRequest](#bytebase-v1-UpdateDatabaseRequest) | repeated | The request message specifying the resources to update. A maximum of 1000 databases can be modified in a batch. |






<a name="bytebase-v1-BatchUpdateDatabasesResponse"></a>

### BatchUpdateDatabasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [Database](#bytebase-v1-Database) | repeated | Databases updated. |






<a name="bytebase-v1-BoundingBox"></a>

### BoundingBox
BoundingBox defines the spatial bounds for GEOMETRY spatial indexes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| xmin | [double](#double) |  | Minimum X coordinate |
| ymin | [double](#double) |  | Minimum Y coordinate |
| xmax | [double](#double) |  | Maximum X coordinate |
| ymax | [double](#double) |  | Maximum Y coordinate |






<a name="bytebase-v1-CheckConstraintMetadata"></a>

### CheckConstraintMetadata
CheckConstraintMetadata is the metadata for check constraints.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a check constraint. |
| expression | [string](#string) |  | The expression is the expression of a check constraint. |
| comment | [string](#string) |  | The comment is the comment of a check constraint. |
| not_enforced | [bool](#bool) |  | Whether the check constraint is not enforced: NOT ENFORCED, NOCHECK of SQL Server, or DISABLE of Hive and Oracle. |
| not_validated | [bool](#bool) |  | Whether the rows that existed when the check constraint was added or enabled were not validated: NOT VALID, WITH NOCHECK of SQL Server, or NOVALIDATE of Oracle. |
| not_for_replication | [bool](#bool) |  | Whether the check constraint is NOT FOR REPLICATION. SQL Server specific field. |
| inherited | [bool](#bool) |  | Whether the table holds the check constraint only because a table it inherits from does. PostgreSQL specific field. |
| rely | [bool](#bool) |  | Whether the optimizer relies on the check constraint. Hive and Oracle specific field. |
| deferrable | [bool](#bool) |  | Whether the check constraint is DEFERRABLE. Oracle specific field. |
| initially_deferred | [bool](#bool) |  | Whether the check constraint is INITIALLY DEFERRED. Oracle specific field. |






<a name="bytebase-v1-CollationMetadata"></a>

### CollationMetadata
CollationMetadata is the metadata for a PostgreSQL collation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a collation. |
| provider | [string](#string) |  | The provider is the locale provider of a collation as PostgreSQL&#39;s collprovider states it: &#34;c&#34; libc, &#34;i&#34; ICU, &#34;b&#34; builtin, or &#34;d&#34; the database default. |
| locale | [string](#string) |  | The locale is the locale an ICU or builtin provider resolves. |
| lc_collate | [string](#string) |  | The lc_collate is the LC_COLLATE a libc provider sorts with. |
| lc_ctype | [string](#string) |  | The lc_ctype is the LC_CTYPE a libc provider classifies with. |
| deterministic | [bool](#bool) | optional | Whether the collation tells two different strings apart. Unset when the engine does not state it. |
| comment | [string](#string) |  | The comment is the comment of a collation. |
| skip_dump | [bool](#bool) |  | Whether to skip this collation during schema dump operations. |
| rules | [string](#string) |  | The rules is the ICU rules a collation tailors its locale with. |






<a name="bytebase-v1-ColumnFamilyMetadata"></a>

### ColumnFamilyMetadata
ColumnFamilyMetadata is a CockroachDB column family: the columns stored
together in one key-value pair.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of the column family. |
| columns | [string](#string) | repeated | The columns are the columns of the column family. |






<a name="bytebase-v1-ColumnMetadata"></a>

### ColumnMetadata
ColumnMetadata is the metadata for columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a column. |
| position | [int32](#int32) |  | The position is the position in columns. |
| has_default | [bool](#bool) |  | Whether default is non-empty. Ignored on input, where default alone decides. |
| default | [string](#string) |  | The default value of column. |
| default_on_null | [bool](#bool) |  | Oracle specific metadata. The default_on_null is the default on null of a column. |
| on_update | [string](#string) |  | The on_update is the on update action of a column. For MySQL like databases, it&#39;s only supported for TIMESTAMP columns with CURRENT_TIMESTAMP as on update value. |
| nullable | [bool](#bool) |  | The nullable is the nullable of a column. |
| type | [string](#string) |  | The type is the type of a column. |
| character_set | [string](#string) |  | The character_set is the character_set of a column. |
| collation | [string](#string) |  | The collation is the collation of a column. |
| comment | [string](#string) |  | The comment is the comment of a column. |
| generation | [GenerationMetadata](#bytebase-v1-GenerationMetadata) |  | The generation is the generation of a column. |
| is_identity | [bool](#bool) |  |  |
| identity_generation | [ColumnMetadata.IdentityGeneration](#bytebase-v1-ColumnMetadata-IdentityGeneration) |  | The identity_generation is for identity columns, PG only. |
| identity_seed | [int64](#int64) |  | The identity_seed is for identity columns, MSSQL only. |
| identity_increment | [int64](#int64) |  | The identity_increment is for identity columns, MSSQL only. |
| default_constraint_name | [string](#string) |  | The default_constraint_name is the name of the default constraint, MSSQL only. In MSSQL, default values are implemented as named constraints. When modifying or dropping a column&#39;s default value, you must reference the constraint by name. This field stores the actual constraint name from the database.

Example: A column definition like: CREATE TABLE employees ( status NVARCHAR(20) DEFAULT &#39;active&#39; )

Will create a constraint with an auto-generated name like &#39;DF__employees__statu__3B75D760&#39; or a user-defined name if specified: ALTER TABLE employees ADD CONSTRAINT DF_employees_status DEFAULT &#39;active&#39; FOR status

To modify the default, you must first drop the existing constraint by name: ALTER TABLE employees DROP CONSTRAINT DF__employees__statu__3B75D760 ALTER TABLE employees ADD CONSTRAINT DF_employees_status DEFAULT &#39;inactive&#39; FOR status

This field is populated when syncing from the database. When empty (e.g., when parsing from SQL files), the system cannot automatically drop the constraint. |
| srid | [uint32](#uint32) | optional | The spatial reference system identifier of a spatial column, MySQL 8.0 only. Unset means the column declares no SRID; presence carries the explicit SRID, including the valid SRID 0. SRS_IDs are unsigned 32-bit (custom SRSs may exceed int32). |
| is_invisible | [bool](#bool) |  | Whether the column is invisible (hidden from SELECT *), MySQL 8.0.23&#43; only. |
| options | [string](#string) | repeated | The options is the list of a foreign table column&#39;s options, each &#34;key=value&#34; with the value unquoted. PostgreSQL specific field. |
| collation_schema | [string](#string) |  | The collation_schema is the schema of the user-defined collation a column names, empty for a collation in pg_catalog. PostgreSQL specific field. |
| default_dropped | [bool](#bool) |  | Whether an explicit ALTER COLUMN DROP DEFAULT removed the default on a nullable column. MySQL, OceanBase and TiDB specific field. |
| generated_invisible_primary_key | [bool](#bool) |  | Whether the column is a generated invisible primary key (my_row_id). MySQL specific field. |
| not_secondary | [bool](#bool) |  | Whether the column is NOT SECONDARY. MySQL specific field. |
| is_rowguidcol | [bool](#bool) |  | Whether the column is its table&#39;s ROWGUIDCOL. SQL Server specific field. |
| character_set_inherited | [bool](#bool) | optional | Whether the column&#39;s character set is inherited from its table rather than declared. Unset when the sync did not record it. MySQL and OceanBase specific field. |
| collation_inherited | [bool](#bool) | optional | Whether the column&#39;s collation is inherited from its table rather than declared. Unset when the sync did not record it. MySQL and OceanBase specific field. |
| without_system_versioning | [bool](#bool) |  | Whether the column of a system-versioned table is declared WITHOUT SYSTEM VERSIONING. MariaDB specific field. |
| sparse | [bool](#bool) |  | Whether the column is SPARSE. SQL Server specific field. |
| inherited | [bool](#bool) |  | Whether the table has the column only because a table it inherits from does. PostgreSQL specific field. |
| not_null_constraint_name | [string](#string) |  | The name of the column&#39;s NOT NULL constraint. Empty when the column is nullable or the server catalogs no such constraint. PostgreSQL 18 and later. |
| not_null_no_inherit | [bool](#bool) |  | Whether the column&#39;s NOT NULL constraint is NO INHERIT. PostgreSQL 18 and later. |
| not_null_not_validated | [bool](#bool) |  | Whether the column&#39;s NOT NULL constraint is NOT VALID. PostgreSQL 18 and later. |
| not_null_inherited | [bool](#bool) |  | Whether the table has the column&#39;s NOT NULL constraint only because a table it inherits from does. PostgreSQL 18 and later. |
| not_null_constraint_comment | [string](#string) |  | The comment on the column&#39;s NOT NULL constraint. PostgreSQL 18 and later. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states of the column beyond the other fields, each clause one entry, e.g. &#34;CODEC(ZSTD(1))&#34; of ClickHouse or &#34;MASKED WITH (FUNCTION = &#39;default()&#39;)&#34; of SQL Server. |
| declared_type | [string](#string) |  | The declared_type is the type as the CREATE states it, with what type leaves out, such as the comments of nested fields. Databricks and Snowflake specific field. |






<a name="bytebase-v1-CompositeTypeAttribute"></a>

### CompositeTypeAttribute



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the attribute. |
| type | [string](#string) |  | The attribute type. User-defined types are always schema-qualified. |
| collation | [string](#string) |  | The non-default collation of the attribute as an emit-ready SQL identifier reference (quoted as needed, schema-qualified when outside pg_catalog), empty otherwise. e.g. `&#34;C&#34;` or `locale.en_us`. |
| comment | [string](#string) |  | The comment describing the attribute. |






<a name="bytebase-v1-CompositeTypeMetadata"></a>

### CompositeTypeMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the composite type. |
| attributes | [CompositeTypeAttribute](#bytebase-v1-CompositeTypeAttribute) | repeated | The ordered attributes of the composite type. |
| comment | [string](#string) |  | The comment describing the composite type. |
| skip_dump | [bool](#bool) |  | Whether to skip this composite type during schema dump operations. |






<a name="bytebase-v1-Database"></a>

### Database



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} {database} is the database name in the instance. |
| state | [State](#bytebase-v1-State) |  | The existence of a database. |
| successful_sync_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The latest synchronization time. |
| project | [string](#string) |  | The project for a database. Format: projects/{project} |
| release | [string](#string) |  | The release that was last applied to this database. Format: projects/{project}/releases/{release_id} Example: projects/my-project/releases/release_20260115-RC00 |
| environment | [string](#string) | optional | The environment resource. Format: environments/prod where prod is the environment resource ID. |
| effective_environment | [string](#string) | optional | The effective environment based on environment tag above and environment tag on the instance. Inheritance follows https://cloud.google.com/resource-manager/docs/tags/tags-overview. |
| labels | [Database.LabelsEntry](#bytebase-v1-Database-LabelsEntry) | repeated | Labels will be used for deployment and policy control. |
| instance_resource | [InstanceResource](#bytebase-v1-InstanceResource) |  | The instance resource. |
| backup_available | [bool](#bool) |  | The database is available for DML prior backup. |
| sync_status | [SyncStatus](#bytebase-v1-SyncStatus) |  | The sync status of the database. |
| sync_error | [string](#string) |  | The error message if sync failed. |






<a name="bytebase-v1-Database-LabelsEntry"></a>

### Database.LabelsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-DatabaseMetadata"></a>

### DatabaseMetadata
DatabaseMetadata is the metadata for databases.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The database metadata name.

Format: instances/{instance}/databases/{database}/metadata or projects/{project}/instances/{instance}/databases/{database}/metadata |
| schemas | [SchemaMetadata](#bytebase-v1-SchemaMetadata) | repeated | The schemas is the list of schemas in a database. |
| character_set | [string](#string) |  | The character_set is the character set of a database. |
| collation | [string](#string) |  | The collation is the collation of a database. |
| extensions | [ExtensionMetadata](#bytebase-v1-ExtensionMetadata) | repeated | The extensions is the list of extensions in a database. |
| owner | [string](#string) |  | The owner of the database. |
| search_path | [string](#string) |  | The search_path is the search path of a PostgreSQL database. |
| event_triggers | [EventTriggerMetadata](#bytebase-v1-EventTriggerMetadata) | repeated | The event_triggers is the list of event triggers in a database. PostgreSQL specific field. |
| datashare | [bool](#bool) |  | Whether the database belongs to a datashare. Redshift specific field. |
| service_name | [string](#string) |  | The service_name is the service name of a database. Oracle specific field. |
| linked_databases | [LinkedDatabaseMetadata](#bytebase-v1-LinkedDatabaseMetadata) | repeated | The linked_databases is the list of database links of a database. |
| default_schema | [string](#string) |  | The default_schema is the default schema of the user that syncs the database, where an unqualified name is created and looked up first. SQL Server specific field. |
| foreign_servers | [ForeignServerMetadata](#bytebase-v1-ForeignServerMetadata) | repeated | The foreign_servers is the list of foreign servers of a database. PostgreSQL specific field. |
| foreign_data_wrappers | [ForeignDataWrapperMetadata](#bytebase-v1-ForeignDataWrapperMetadata) | repeated | The foreign_data_wrappers is the list of foreign data wrappers a database declares itself, excluding those an extension provides. PostgreSQL specific field. |
| placement_policy | [string](#string) |  | The placement_policy is the name of the database&#39;s PLACEMENT POLICY. TiDB specific field. |
| tiflash_replica_count | [int32](#int32) |  | The tiflash_replica_count is the database&#39;s TIFLASH REPLICA count. TiDB specific field. |
| tiflash_location_labels | [string](#string) | repeated | The tiflash_location_labels is the LOCATION LABELS of the database&#39;s TiFlash replicas. TiDB specific field. |
| alters | [string](#string) | repeated | The alters is what ALTER DATABASE sets on the database, each as the statement writes it after the name, e.g. &#34;SET TAG S.T=&#39;v&#39;&#34;. Snowflake and Spanner specific field. |
| other_objects | [ObjectMetadata](#bytebase-v1-ObjectMetadata) | repeated | The other_objects is the list of objects of the database, not of a schema, that no other list holds: a PLACEMENT, LOCALITY GROUP or ROLE of Spanner, or a PARTITION FUNCTION or PARTITION SCHEME of SQL Server. |
| grant_statements | [string](#string) | repeated | The grant_statements is what the database grants to its roles, each a whole statement. Spanner specific field. |






<a name="bytebase-v1-DatabaseSDLSchema"></a>

### DatabaseSDLSchema
DatabaseSDLSchema contains the schema in SDL format.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [bytes](#bytes) |  | The SDL schema content. - For SINGLE_FILE format: contains the complete SDL schema as a text string. - For MULTI_FILE format: contains the ZIP archive as binary data. |
| content_type | [string](#string) |  | The MIME type of the schema content. Indicates how the client should interpret the schema field. Examples: - &#34;text/plain; charset=utf-8&#34; for SINGLE_FILE format - &#34;application/zip&#34; for MULTI_FILE format |






<a name="bytebase-v1-DatabaseSchema"></a>

### DatabaseSchema
DatabaseSchema is the metadata for databases.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema dump from database. |






<a name="bytebase-v1-DependencyColumn"></a>

### DependencyColumn
DependencyColumn is the metadata for dependency columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema is the schema of a reference column. |
| table | [string](#string) |  | The table is the table of a reference column. |
| column | [string](#string) |  | The column is the name of a reference column. |






<a name="bytebase-v1-DependencyTable"></a>

### DependencyTable



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema is the schema of a reference table. |
| table | [string](#string) |  | The table is the name of a reference table. |






<a name="bytebase-v1-DiffMetadataRequest"></a>

### DiffMetadataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The database whose current schema is the diff source. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| target_metadata | [DatabaseMetadata](#bytebase-v1-DatabaseMetadata) |  | The metadata of the target schema. The source metadata and the engine are read from the database, so only the target travels in the request. Must describe the COMPLETE target schema: the diff runs against the full stored source, so any object omitted from the target (for example by a truncated metadata fetch) is treated as dropped. |






<a name="bytebase-v1-DiffMetadataResponse"></a>

### DiffMetadataResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| diff | [string](#string) |  | The generated migration statements. |






<a name="bytebase-v1-DiffSchemaRequest"></a>

### DiffSchemaRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database or changelog. Format: database: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} changelog: instances/{instance}/databases/{database}/changelogs/{changelog} or projects/{project}/instances/{instance}/databases/{database}/changelogs/{changelog} |
| changelog | [string](#string) |  | The resource name of the changelog Format: instances/{instance}/databases/{database}/changelogs/{changelog} or projects/{project}/instances/{instance}/databases/{database}/changelogs/{changelog} |
| database | [string](#string) |  | The database whose latest synced schema is the target. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |






<a name="bytebase-v1-DiffSchemaResponse"></a>

### DiffSchemaResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| diff | [string](#string) |  |  |






<a name="bytebase-v1-DimensionConstraint"></a>

### DimensionConstraint
DimensionConstraint defines constraints for a spatial dimension.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| dimension | [string](#string) |  | Dimension name/type (X, Y, Z, M, etc.) |
| min_value | [double](#double) |  | Minimum value for this dimension |
| max_value | [double](#double) |  | Maximum value for this dimension |
| tolerance | [double](#double) |  | Tolerance for this dimension |






<a name="bytebase-v1-DimensionalConfig"></a>

### DimensionalConfig
DimensionalConfig defines dimensional and constraint parameters for spatial indexes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| dimensions | [int32](#int32) |  | Number of dimensions (2-4, default 2) |
| data_type | [string](#string) |  | Spatial data type (GEOMETRY, GEOGRAPHY, POINT, POLYGON, etc.) |
| srid | [int32](#int32) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. A column&#39;s SRID is ColumnMetadata.srid. |
| constraints | [DimensionConstraint](#bytebase-v1-DimensionConstraint) | repeated | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| operator_class | [string](#string) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| layer_gtype | [string](#string) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| parallel_build | [bool](#bool) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |






<a name="bytebase-v1-DomainMetadata"></a>

### DomainMetadata
DomainMetadata is the metadata for a PostgreSQL domain.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a domain. |
| base_type | [string](#string) |  | The base_type is the type the domain is over, with its modifiers, schema-qualified when it is not a pg_catalog type. |
| collation | [string](#string) |  | The collation is the collation the domain declares, when it is not its base type&#39;s. |
| default | [string](#string) |  | The default is the default expression of a domain. |
| not_null | [bool](#bool) |  | Whether the domain is NOT NULL. |
| check_constraints | [CheckConstraintMetadata](#bytebase-v1-CheckConstraintMetadata) | repeated | The check_constraints is the list of check constraints of a domain. |
| comment | [string](#string) |  | The comment is the comment of a domain. |
| skip_dump | [bool](#bool) |  | Whether to skip this domain during schema dump operations. |






<a name="bytebase-v1-EnumTypeMetadata"></a>

### EnumTypeMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of a type. |
| values | [string](#string) | repeated | The enum values of a type. |
| comment | [string](#string) |  | The comment describing the enum type. |
| skip_dump | [bool](#bool) |  | Whether to skip this enum type during schema dump operations. |






<a name="bytebase-v1-EventMetadata"></a>

### EventMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the event. |
| definition | [string](#string) |  | **Deprecated.** The whole CREATE EVENT statement of a database that an older version synced, when its parts could not be read from it. Empty otherwise: the other fields state the event. |
| time_zone | [string](#string) |  | The time zone of the event. |
| sql_mode | [string](#string) |  | The SQL mode setting for the event. |
| character_set_client | [string](#string) |  | The character set used by the client creating the event. |
| collation_connection | [string](#string) |  | The collation used for the connection when creating the event. |
| comment | [string](#string) |  | The comment is the comment of an event. |
| definer | [string](#string) |  | The account the event runs as, as user@host. |
| execute_at | [string](#string) |  | When a one-time event runs, as &#34;YYYY-MM-DD hh:mm:ss&#34;. |
| interval_value | [string](#string) |  | How often a recurring event runs: a value and its unit, e.g. &#34;1&#34; and &#34;DAY&#34;, or &#34;1:30&#34; and &#34;MINUTE_SECOND&#34;. |
| interval_field | [string](#string) |  |  |
| starts | [string](#string) |  | When a recurring event first may run, or empty. |
| ends | [string](#string) |  | When a recurring event last may run, or empty. |
| status | [EventMetadata.Status](#bytebase-v1-EventMetadata-Status) |  | The status of the event. |
| on_completion_preserve | [bool](#bool) |  | Whether the event is kept after its last run (ON COMPLETION PRESERVE). |
| body | [string](#string) |  | The statement the event runs. Empty where the account may not read it. |






<a name="bytebase-v1-EventTriggerMetadata"></a>

### EventTriggerMetadata
EventTriggerMetadata is the metadata for a PostgreSQL event trigger.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of an event trigger. |
| event | [string](#string) |  | The event is the event an event trigger fires on, e.g. &#34;ddl_command_end&#34;. |
| tags | [string](#string) | repeated | The tags is the list of command tags an event trigger filters on, e.g. &#34;CREATE TABLE&#34;. |
| function_schema | [string](#string) |  | The function_schema is the schema of the function an event trigger runs. |
| function_name | [string](#string) |  | The function_name is the name of the function an event trigger runs. |
| enabled | [bool](#bool) |  | Whether the event trigger is enabled. |
| definition | [string](#string) |  | **Deprecated.** Not stored: the other fields state the event trigger, so it is never returned and is ignored on input. |
| comment | [string](#string) |  | The comment is the comment of an event trigger. |
| skip_dump | [bool](#bool) |  | Whether to skip this event trigger during schema dump operations. |
| enable_mode | [string](#string) |  | The enable_mode is ALWAYS or REPLICA: whether the event trigger also, or only, fires for replicated changes. Empty for any other event trigger. PostgreSQL specific field. |






<a name="bytebase-v1-ExcludeConstraintMetadata"></a>

### ExcludeConstraintMetadata
ExcludeConstraintMetadata is the metadata for a PostgreSQL EXCLUDE
constraint.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of an EXCLUDE constraint. |
| expression | [string](#string) |  | The expression is the full constraint definition including the EXCLUDE keyword, e.g. &#34;EXCLUDE USING gist (room_id WITH =, during WITH &amp;&amp;)&#34;. |
| comment | [string](#string) |  | The comment is the comment of an EXCLUDE constraint. |






<a name="bytebase-v1-ExtensionMetadata"></a>

### ExtensionMetadata
ExtensionMetadata is the metadata for extensions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of an extension. |
| schema | [string](#string) |  | The schema is the extension that is installed to. But the extension usage is not limited to the schema. |
| version | [string](#string) |  | The version is the version of an extension. |
| description | [string](#string) |  | The description is the description of an extension. |






<a name="bytebase-v1-ExternalTableMetadata"></a>

### ExternalTableMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a external table. |
| external_server_name | [string](#string) |  | The external_server_name is the name of the external server. |
| external_database_name | [string](#string) |  | The external_database_name is the name of the external database. |
| columns | [ColumnMetadata](#bytebase-v1-ColumnMetadata) | repeated | The columns is the ordered list of columns in a foreign table. |
| options | [string](#string) | repeated | The options is the list of foreign table options, each &#34;key=value&#34; with the value unquoted. PostgreSQL specific field. |
| location | [string](#string) |  | The location is the LOCATION of an external table. Databricks, Hive and OceanBase specific field. |
| format | [string](#string) |  | The format is the FORMAT clause of an external table without the FORMAT keyword and its parentheses, e.g. &#34;TYPE = &#39;CSV&#39;&#34;. OceanBase specific field. |
| skip_dump | [bool](#bool) |  | Whether to skip this external table during schema dump operations. |
| check_constraints | [CheckConstraintMetadata](#bytebase-v1-CheckConstraintMetadata) | repeated | The check_constraints is the list of check constraints on a foreign table. |
| pattern | [string](#string) |  | The pattern is the PATTERN file filter of an external table. OceanBase specific field. |
| triggers | [TriggerMetadata](#bytebase-v1-TriggerMetadata) | repeated | The triggers is the list of triggers on a foreign table. |
| auto_refresh | [string](#string) |  | The auto_refresh is the AUTO_REFRESH policy of an external table, e.g. &#34;IMMEDIATE&#34;. OceanBase specific field. |
| comment | [string](#string) |  | The comment is the comment of a foreign table. |
| partitions | [TablePartitionMetadata](#bytebase-v1-TablePartitionMetadata) | repeated | The partitions is the list of partitions of an external table. Hive specific field. |
| indexes | [IndexMetadata](#bytebase-v1-IndexMetadata) | repeated | The indexes is the list of primary and unique keys, which no engine enforces here. Databricks, Hive and Snowflake specific field. |
| foreign_keys | [ForeignKeyMetadata](#bytebase-v1-ForeignKeyMetadata) | repeated | The foreign_keys is the list of foreign keys. Databricks, Hive and Snowflake specific field. |
| sorting_keys | [string](#string) | repeated | As TableMetadata.sorting_keys. Databricks specific field. |
| kind | [string](#string) |  | The kind is TABLE for a table that Hive stored as external and that only CREATE TABLE makes, or empty. |
| clauses | [string](#string) | repeated | As TableMetadata.clauses. Databricks, Hive and Snowflake specific field. |
| partition_by | [string](#string) |  | As TableMetadata.partition_by. Databricks, Hive and Snowflake specific field. |
| alters | [string](#string) | repeated | As TableMetadata.alters. Snowflake specific field. |






<a name="bytebase-v1-ForeignDataWrapperMetadata"></a>

### ForeignDataWrapperMetadata
ForeignDataWrapperMetadata is the metadata for a PostgreSQL foreign data
wrapper.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a foreign data wrapper. |
| handler | [string](#string) |  | The handler is the handler function of a foreign data wrapper, empty when it declares none. |
| validator | [string](#string) |  | The validator is the validator function of a foreign data wrapper, empty when it declares none. |
| options | [string](#string) | repeated | The options is the list of wrapper options, each &#34;key=value&#34; with the value unquoted. |






<a name="bytebase-v1-ForeignKeyMetadata"></a>

### ForeignKeyMetadata
ForeignKeyMetadata is the metadata for foreign keys.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a foreign key. |
| columns | [string](#string) | repeated | The columns are the ordered referencing columns of a foreign key. |
| referenced_schema | [string](#string) |  | The referenced_schema is the referenced schema name of a foreign key. It is an empty string for databases without such concept such as MySQL. |
| referenced_table | [string](#string) |  | The referenced_table is the referenced table name of a foreign key. |
| referenced_columns | [string](#string) | repeated | The referenced_columns are the ordered referenced columns of a foreign key. |
| on_delete | [string](#string) |  | The on_delete is the on delete action of a foreign key. |
| on_update | [string](#string) |  | The on_update is the on update action of a foreign key. |
| match_type | [string](#string) |  | The match_type is the match type of a foreign key. The match_type is the PostgreSQL specific field. It&#39;s empty string for other databases. |
| comment | [string](#string) |  | The comment is the comment of a foreign key. |
| not_enforced | [bool](#bool) |  | Whether the foreign key is disabled by SQL Server&#39;s NOCHECK CONSTRAINT. |
| not_validated | [bool](#bool) |  | Whether the foreign key is enforced but the rows that existed when it was added or enabled were not validated (SQL Server&#39;s WITH NOCHECK). |
| not_for_replication | [bool](#bool) |  | Whether the foreign key is NOT FOR REPLICATION. SQL Server specific field. |
| deferrable | [bool](#bool) |  | Whether the foreign key is DEFERRABLE. PostgreSQL specific field. |
| initially_deferred | [bool](#bool) |  | Whether the foreign key is INITIALLY DEFERRED. PostgreSQL specific field. |
| period | [bool](#bool) |  | Whether the foreign key is temporal, declared with PERIOD. PostgreSQL 18 and later. |
| rely | [bool](#bool) |  | Whether the optimizer relies on the foreign key. Databricks, Hive, Oracle and Snowflake specific field. |
| referenced_database | [string](#string) |  | The referenced_database is the referenced table&#39;s database, when it is another one. Databricks, Hive and Snowflake specific field. |






<a name="bytebase-v1-ForeignServerMetadata"></a>

### ForeignServerMetadata
ForeignServerMetadata is the metadata for a PostgreSQL foreign server.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a foreign server. |
| fdw | [string](#string) |  | The fdw is the foreign data wrapper a server uses, e.g. &#34;postgres_fdw&#34;. |
| options | [string](#string) | repeated | The options is the list of server options, each &#34;key=value&#34; with the value unquoted. |
| type | [string](#string) | optional | The type is the server&#39;s TYPE clause. Unset when the server declares none. |
| version | [string](#string) | optional | The version is the server&#39;s VERSION clause. Unset when the server declares none. |






<a name="bytebase-v1-FunctionMetadata"></a>

### FunctionMetadata
FunctionMetadata is the metadata for functions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a function. |
| definition | [string](#string) |  | The definition is the definition of a function. |
| signature | [string](#string) |  | The signature is the name with the number and type of input arguments the function takes. |
| character_set_client | [string](#string) |  | MySQL specific metadata. |
| collation_connection | [string](#string) |  |  |
| database_collation | [string](#string) |  |  |
| sql_mode | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| dependency_tables | [DependencyTable](#bytebase-v1-DependencyTable) | repeated | The dependency_tables is the list of dependency tables of a function. For PostgreSQL, it&#39;s the list of tables that the function depends on the return type definition. |
| skip_dump | [bool](#bool) |  |  |
| alters | [string](#string) | repeated | As TableMetadata.alters. Snowflake specific field. |






<a name="bytebase-v1-GenerationMetadata"></a>

### GenerationMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [GenerationMetadata.Type](#bytebase-v1-GenerationMetadata-Type) |  |  |
| expression | [string](#string) |  |  |






<a name="bytebase-v1-GetDatabaseMetadataRequest"></a>

### GetDatabaseMetadataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database to retrieve metadata. Format: instances/{instance}/databases/{database}/metadata or projects/{project}/instances/{instance}/databases/{database}/metadata |
| filter | [string](#string) |  | Filter is used to filter databases returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - schema: the schema name, support &#34;==&#34; operator. - table: the table name, support &#34;==&#34; and &#34;.contains()&#34; operator.

For example: schema == &#34;schema-a&#34; table == &#34;table-a&#34; table.contains(&#34;table-a&#34;) schema == &#34;schema-a&#34; &amp;&amp; table.contains(&#34;sample&#34;) The filter is used to search for tables containing &#34;sample&#34; in the schema &#34;schemas/schema-a&#34;. The column masking level will only be returned when a table filter is used. |
| limit | [int32](#int32) |  | Limit the response size of returned table metadata per schema. For example, if the database has 3 schemas, and each schema has 100 tables, if limit is 20, then only 20 tables will be returned for each schema, total 60 tables. Default 0, means no limit. |






<a name="bytebase-v1-GetDatabaseRequest"></a>

### GetDatabaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database to retrieve. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |






<a name="bytebase-v1-GetDatabaseSDLSchemaRequest"></a>

### GetDatabaseSDLSchemaRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database to retrieve SDL schema. Format: instances/{instance}/databases/{database}/sdlSchema or projects/{project}/instances/{instance}/databases/{database}/sdlSchema |
| format | [GetDatabaseSDLSchemaRequest.SDLFormat](#bytebase-v1-GetDatabaseSDLSchemaRequest-SDLFormat) |  | The format of the SDL schema output. |






<a name="bytebase-v1-GetDatabaseSchemaRequest"></a>

### GetDatabaseSchemaRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database to retrieve schema. Format: instances/{instance}/databases/{database}/schema or projects/{project}/instances/{instance}/databases/{database}/schema |






<a name="bytebase-v1-GetSchemaStringRequest"></a>

### GetSchemaStringRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| type | [GetSchemaStringRequest.ObjectType](#bytebase-v1-GetSchemaStringRequest-ObjectType) |  |  |
| schema | [string](#string) |  | It&#39;s empty for DATABASE. |
| object | [string](#string) |  | It&#39;s empty for DATABASE and SCHEMA. |
| metadata | [DatabaseMetadata](#bytebase-v1-DatabaseMetadata) |  | If use the metadata to generate the schema string, the type is OBJECT_TYPE_UNSPECIFIED. Also the schema and object are empty. |






<a name="bytebase-v1-GetSchemaStringResponse"></a>

### GetSchemaStringResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema_string | [string](#string) |  |  |






<a name="bytebase-v1-GridLevel"></a>

### GridLevel
GridLevel defines a tessellation grid level with its density.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| level | [int32](#int32) |  | Grid level number (1-4 for SQL Server) |
| density | [string](#string) |  | Grid density (LOW, MEDIUM, HIGH) |






<a name="bytebase-v1-IndexConstraintMetadata"></a>

### IndexConstraintMetadata
IndexConstraintMetadata is the metadata for a constraint an index enforces.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a constraint. |
| columns | [string](#string) | repeated | The columns is the ordered key columns or expressions of a constraint. |
| primary | [bool](#bool) |  | Whether the constraint is the primary key. |






<a name="bytebase-v1-IndexMetadata"></a>

### IndexMetadata
IndexMetadata is the metadata for indexes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of an index. |
| expressions | [string](#string) | repeated | The expressions are the ordered columns or expressions of an index. This could refer to a column or an expression. |
| key_length | [int64](#int64) | repeated | The key_lengths are the ordered key lengths of an index. If the key length is not specified, it&#39;s -1. |
| descending | [bool](#bool) | repeated | The descending is the ordered descending of an index. |
| type | [string](#string) |  | The type is the type of an index. |
| unique | [bool](#bool) |  | The unique is whether the index is unique. |
| primary | [bool](#bool) |  | The primary is whether the index is a primary key index. |
| visible | [bool](#bool) |  | The visible is whether the index is visible. |
| comment | [string](#string) |  | The comment is the comment of an index. |
| definition | [string](#string) |  | **Deprecated.** What an older version stored of an index, such as its CREATE INDEX statement in PostgreSQL. Empty for a database synced since: the other fields state the index. |
| parent_index_schema | [string](#string) |  | The schema name of the parent index. |
| parent_index_name | [string](#string) |  | The index name of the parent index. |
| granularity | [int64](#int64) |  | The number of granules in the block. It&#39;s a ClickHouse specific field. |
| is_constraint | [bool](#bool) |  | It&#39;s a PostgreSQL specific field. The unique constraint and unique index are not the same thing in PostgreSQL. |
| spatial_config | [SpatialIndexConfig](#bytebase-v1-SpatialIndexConfig) |  | Spatial index configuration for spatial databases like SQL Server, PostgreSQL with PostGIS, etc. |
| opclass_names | [string](#string) | repeated | https://www.postgresql.org/docs/current/catalog-pg-opclass.html Name of the operator class for each column. (PostgreSQL specific). |
| opclass_defaults | [bool](#bool) | repeated | True if the operator class is the default. (PostgreSQL specific). |
| constraints | [IndexConstraintMetadata](#bytebase-v1-IndexConstraintMetadata) | repeated | The constraints is the list of constraints an index enforces. PostgreSQL and Oracle keep a constraint and its index as differently named objects, and Oracle may share one index between several constraints. |
| vector | [bool](#bool) |  | Whether the index is a VECTOR INDEX. TiDB specific field. |
| global | [bool](#bool) |  | Whether the index is a GLOBAL index of a partitioned table. TiDB specific field. |
| scope | [string](#string) |  | The scope is the index scope: GLOBAL, LOCAL, or empty. OceanBase specific field. |
| storing_columns | [string](#string) | repeated | The storing_columns is the list of STORING columns an index carries. OceanBase specific field. |
| vector_params | [string](#string) | repeated | The vector_params is the list of VECTOR INDEX WITH (...) parameters, each &#34;KEY=VALUE&#34;. OceanBase specific field. |
| parser | [string](#string) |  | The parser is the WITH PARSER name of a full-text index. OceanBase specific field. |
| parser_properties | [IndexMetadata.ParserPropertiesEntry](#bytebase-v1-IndexMetadata-ParserPropertiesEntry) | repeated | The parser_properties is the PARSER_PROPERTIES of a full-text index. OceanBase specific field. |
| key_block_size | [int64](#int64) |  | The key_block_size is the index&#39;s KEY_BLOCK_SIZE, 0 when unset. |
| without_overlaps | [bool](#bool) |  | Whether the key ends in the table&#39;s application-time period, declared WITHOUT OVERLAPS; the last two expressions are then the period&#39;s end and start columns. MariaDB specific field. |
| data_compression | [string](#string) |  | The DATA_COMPRESSION of the index: ROW or PAGE for a rowstore index, COLUMNSTORE_ARCHIVE for a columnstore one. Empty for the default. SQL Server specific field. |
| deferrable | [bool](#bool) |  | Whether the primary key or unique constraint the index backs is DEFERRABLE. PostgreSQL specific field. |
| initially_deferred | [bool](#bool) |  | Whether the primary key or unique constraint the index backs is INITIALLY DEFERRED. PostgreSQL specific field. |
| constraint_comment | [string](#string) |  | The comment on the primary key or unique constraint the index backs, where the engine keeps it apart from the comment on the index. CockroachDB specific field. |
| predicate | [string](#string) |  | The predicate is the condition of the rows the index holds, or empty for all rows. CockroachDB, PostgreSQL, Spanner and SQL Server specific field. |
| options | [string](#string) | repeated | The options is the list of the index&#39;s settings, each &#34;name=value&#34;. |
| rely | [bool](#bool) |  | Whether the optimizer relies on the key the index backs. Databricks, Hive, Oracle and Snowflake specific field. |
| collations | [string](#string) | repeated | The collations is the collation of each key as SQL, empty for a column&#39;s own. The list is empty when every key has its column&#39;s. PostgreSQL specific field. |
| nulls_first | [bool](#bool) | repeated | The nulls_first is whether each key sorts nulls first. The list is empty when every key has the default: last ascending, first descending. PostgreSQL specific field. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, each clause one entry, e.g. &#34;NULLS NOT DISTINCT&#34; of PostgreSQL. &#34;WITHOUT INDEX&#34; of CockroachDB is a unique constraint that no index backs. |
| disabled | [bool](#bool) |  | Whether ALTER INDEX DISABLE turned the index off. SQL Server specific field. |
| not_enforced | [bool](#bool) |  | Whether the constraint the index backs is not enforced. Oracle specific field. |
| not_validated | [bool](#bool) |  | Whether the rows that existed when the constraint the index backs was added were not validated. Oracle specific field. |






<a name="bytebase-v1-IndexMetadata-ParserPropertiesEntry"></a>

### IndexMetadata.ParserPropertiesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-LinkedDatabaseMetadata"></a>

### LinkedDatabaseMetadata
LinkedDatabaseMetadata is the metadata for a database link.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a database link. |
| username | [string](#string) |  | The username is the user a database link connects as. |
| host | [string](#string) |  | The host is the host a database link connects to. |






<a name="bytebase-v1-ListDatabasesRequest"></a>

### ListDatabasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | - projects/{project}: list databases in a project, require &#34;bb.databases.list&#34; permission. - workspaces/{id}: list databases in the workspace, require &#34;bb.databases.list&#34; permission. - instances/{instance}: list databases in an instance, require &#34;bb.instances.get&#34; permission. - projects/{project}/instances/{instance}: list databases in a project instance, require &#34;bb.instances.get&#34; permission. |
| page_size | [int32](#int32) |  | The maximum number of databases to return. The service may return fewer than this value. If unspecified, at most 10 databases will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListDatabases` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListDatabases` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter databases returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - environment: the environment full name in &#34;environments/{id}&#34; format, support &#34;==&#34; operator. - name: the database name, support &#34;.contains()&#34; operator; or the full name in &#34;instances/{id}/databases/{name}&#34; or &#34;projects/{project}/instances/{id}/databases/{name}&#34; format, support &#34;in [xx]&#34; operator. - project: the project full name in &#34;projects/{id}&#34; format, support &#34;==&#34; operator. - instance: the instance full name in &#34;instances/{id}&#34; or &#34;projects/{project}/instances/{id}&#34; format, support &#34;==&#34; operator. - engine: the database engine, check Engine enum for values. Support &#34;==&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operator. - exclude_unassigned: should be &#34;true&#34; or &#34;false&#34;, will not show unassigned databases if it&#39;s true, support &#34;==&#34; operator. - table: filter by the database table, support &#34;==&#34; and &#34;.contains()&#34; operator. - labels.{key}: the database label, support &#34;==&#34; and &#34;in&#34; operators.

For example: environment == &#34;environments/{environment resource id}&#34; environment == &#34;&#34; (find databases which environment is not set) project == &#34;projects/{project resource id}&#34; instance == &#34;instances/{instance resource id}&#34; instance == &#34;projects/{project resource id}/instances/{instance resource id}&#34; name.contains(&#34;database name&#34;) name in [&#34;instances/{instance resource id}/databases/{database name}&#34;] engine == &#34;MYSQL&#34; engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;] !(engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;]) exclude_unassigned == true table == &#34;sample&#34; table.contains(&#34;sam&#34;) labels.environment == &#34;production&#34; labels.region == &#34;asia&#34; labels.region in [&#34;asia&#34;, &#34;europe&#34;]

You can combine filter conditions like: environment == &#34;environments/prod&#34; &amp;&amp; name.contains(&#34;employee&#34;) |
| show_deleted | [bool](#bool) |  | Show deleted database if specified. |
| order_by | [string](#string) |  | The order by of databases. Support name, project, instance. The default sorting order is ascending. For example: - order_by = &#34;name&#34; - order by name ascending - order_by = &#34;name desc&#34; - order_by = &#34;name desc, project asc&#34; |






<a name="bytebase-v1-ListDatabasesResponse"></a>

### ListDatabasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [Database](#bytebase-v1-Database) | repeated | The databases from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-MaterializedViewMetadata"></a>

### MaterializedViewMetadata
MaterializedViewMetadata is the metadata for materialized views.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a materialized view. |
| definition | [string](#string) |  | The definition is the query of a materialized view. For an Oracle database that an older version synced, the refresh clause stands before it. |
| comment | [string](#string) |  | The comment is the comment of a materialized view. |
| dependency_columns | [DependencyColumn](#bytebase-v1-DependencyColumn) | repeated | The dependency_columns is the list of dependency columns of a materialized view. |
| triggers | [TriggerMetadata](#bytebase-v1-TriggerMetadata) | repeated | The columns is the ordered list of columns in a table. |
| indexes | [IndexMetadata](#bytebase-v1-IndexMetadata) | repeated | The indexes is the list of indexes in a table. |
| skip_dump | [bool](#bool) |  |  |
| columns | [ColumnMetadata](#bytebase-v1-ColumnMetadata) | repeated | The columns is the ordered list of columns in a materialized view. |
| tablespace | [string](#string) |  | The tablespace is the tablespace of a materialized view&#39;s container. Oracle specific field. |
| partitions | [TablePartitionMetadata](#bytebase-v1-TablePartitionMetadata) | repeated | The partitions is the list of partitions of a materialized view&#39;s container. Oracle specific field. |
| storage_parameters | [string](#string) | repeated | The storage_parameters are the materialized view&#39;s storage parameters, as TableMetadata states a table&#39;s. PostgreSQL specific field. |
| refresh | [string](#string) |  | The refresh is when the view is built and refreshed, e.g. &#34;REFRESH ASYNC&#34; of StarRocks or &#34;REFRESH FAST&#34; of Oracle. |
| foreign_keys | [ForeignKeyMetadata](#bytebase-v1-ForeignKeyMetadata) | repeated | The foreign_keys is the list of foreign keys. Databricks specific field. |
| sorting_keys | [string](#string) | repeated | As TableMetadata.sorting_keys. Databricks, Snowflake and StarRocks specific field. |
| clauses | [string](#string) | repeated | As TableMetadata.clauses. |
| partition_by | [string](#string) |  | As TableMetadata.partition_by. |
| kind | [string](#string) |  | The kind is the words between CREATE and the name when they are not MATERIALIZED VIEW, e.g. &#34;STREAMING TABLE&#34; of Databricks or &#34;SECURE MATERIALIZED VIEW&#34; of Snowflake. |
| elements | [string](#string) | repeated | As TableMetadata.elements, e.g. the expectations of Databricks. |
| alters | [string](#string) | repeated | As TableMetadata.alters. Snowflake specific field. |






<a name="bytebase-v1-MongoDBViewMetadata"></a>

### MongoDBViewMetadata
MongoDBViewMetadata is what a MongoDB view runs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| view_on | [string](#string) |  | The view_on is the collection or view the view reads. |
| pipeline | [string](#string) |  | The pipeline is the aggregation pipeline, as an Extended JSON array. |
| options | [string](#string) |  | The options is the view&#39;s other options, such as its collation, as an Extended JSON document. |






<a name="bytebase-v1-NotNullConstraintMetadata"></a>

### NotNullConstraintMetadata
NotNullConstraintMetadata is a NOT NULL constraint of a PostgreSQL 18 and
later partition.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  | The column the constraint holds. |
| name | [string](#string) |  | The name of the constraint. |
| no_inherit | [bool](#bool) |  | Whether the constraint is NO INHERIT. |
| not_validated | [bool](#bool) |  | Whether the constraint is NOT VALID. |
| comment | [string](#string) |  | The comment on the constraint. |






<a name="bytebase-v1-ObjectMetadata"></a>

### ObjectMetadata
ObjectMetadata is the metadata for an object that has no message of its own.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [string](#string) |  | The type is the kind of the object as its CREATE writes it, e.g. &#34;FILE FORMAT&#34;. |
| name | [string](#string) |  | The name is the name of the object. |
| definition | [string](#string) |  | The definition is the whole CREATE statement, for an object whose engine states nothing else. The clauses are then empty. |
| clauses | [string](#string) | repeated | The clauses is what follows the name in the CREATE, each clause one entry that starts with its keywords. |
| alters | [string](#string) | repeated | As TableMetadata.alters. |






<a name="bytebase-v1-PackageBodyMetadata"></a>

### PackageBodyMetadata
PackageBodyMetadata is a MariaDB package&#39;s CREATE PACKAGE BODY, with the
session it was created under, which may differ from the specification&#39;s.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| definition | [string](#string) |  | The CREATE PACKAGE BODY statement. |
| character_set_client | [string](#string) |  |  |
| collation_connection | [string](#string) |  |  |
| sql_mode | [string](#string) |  |  |






<a name="bytebase-v1-PackageMetadata"></a>

### PackageMetadata
PackageMetadata is the metadata for packages.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a package. |
| definition | [string](#string) |  | The definition is the definition of a package. |
| body | [PackageBodyMetadata](#bytebase-v1-PackageBodyMetadata) |  | The body of a MariaDB package, unset when it has none. MariaDB&#39;s definition is the specification alone. |
| character_set_client | [string](#string) |  | MySQL specific metadata, of the specification. |
| collation_connection | [string](#string) |  |  |
| database_collation | [string](#string) |  |  |
| sql_mode | [string](#string) |  |  |






<a name="bytebase-v1-PeriodMetadata"></a>

### PeriodMetadata
PeriodMetadata is a period a table declares over two of its columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the period. |
| start_column | [string](#string) |  | The column holding the period&#39;s start. |
| end_column | [string](#string) |  | The column holding the period&#39;s end. |






<a name="bytebase-v1-PolicyMetadata"></a>

### PolicyMetadata
PolicyMetadata is the metadata for a PostgreSQL row-level security policy.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of the policy. |
| restrictive | [bool](#bool) |  | Whether the policy is AS RESTRICTIVE rather than PERMISSIVE. |
| command | [string](#string) |  | The command the policy applies to: ALL, SELECT, INSERT, UPDATE or DELETE. |
| roles | [string](#string) | repeated | The roles the policy applies to; &#34;public&#34; is PUBLIC. |
| using_expression | [string](#string) |  | The USING expression, or empty. |
| check_expression | [string](#string) |  | The WITH CHECK expression, or empty. |
| comment | [string](#string) |  | The comment is the comment of the policy. |






<a name="bytebase-v1-ProcedureMetadata"></a>

### ProcedureMetadata
ProcedureMetadata is the metadata for procedures.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a procedure. |
| definition | [string](#string) |  | The definition is the definition of a procedure. |
| signature | [string](#string) |  | The signature is the name with the number and type of input arguments the procedure takes. |
| character_set_client | [string](#string) |  | MySQL specific metadata. |
| collation_connection | [string](#string) |  |  |
| database_collation | [string](#string) |  |  |
| sql_mode | [string](#string) |  |  |
| comment | [string](#string) |  | The comment is the comment of a procedure. |
| skip_dump | [bool](#bool) |  |  |
| alters | [string](#string) | repeated | As TableMetadata.alters. Snowflake specific field. |






<a name="bytebase-v1-RangeTypeMetadata"></a>

### RangeTypeMetadata
RangeTypeMetadata is the metadata for a PostgreSQL range type.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a range type. |
| subtype | [string](#string) |  | The subtype is the type a range covers, schema-qualified when it is not a pg_catalog type. |
| subtype_opclass | [string](#string) |  | The subtype_opclass is the operator class of the subtype, when it is not the subtype&#39;s default. |
| collation | [string](#string) |  | The collation is the collation the subtype is compared with, when it is not the subtype&#39;s own. |
| canonical | [string](#string) |  | The canonical is the function that turns a range into its canonical form. |
| subtype_diff | [string](#string) |  | The subtype_diff is the function that subtracts two subtype values. |
| multirange_name | [string](#string) |  | The multirange_name is the name of the multirange type the server made beside the range type. |
| comment | [string](#string) |  | The comment is the comment of a range type. |
| skip_dump | [bool](#bool) |  | Whether to skip this range type during schema dump operations. |






<a name="bytebase-v1-RuleMetadata"></a>

### RuleMetadata
RuleMetadata is the metadata for a PostgreSQL rule.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a rule. |
| event | [string](#string) |  | The event is the event of a rule: SELECT, INSERT, UPDATE, or DELETE. |
| condition | [string](#string) |  | The condition is the WHERE condition of a rule, empty when it has none. |
| action | [string](#string) |  | The action is the command or commands a rule runs. |
| instead | [bool](#bool) |  | Whether the rule is a DO INSTEAD rule. |
| enabled | [bool](#bool) |  | Whether the rule is enabled. |
| definition | [string](#string) |  | **Deprecated.** The full CREATE RULE statement of a database that an older version synced, whose action holds it too. Empty otherwise: the other fields state the rule. |
| enable_mode | [string](#string) |  | The enable_mode is ALWAYS or REPLICA: whether the rule also, or only, fires for replicated changes. Empty for any other rule. PostgreSQL specific field. |






<a name="bytebase-v1-SchemaIndexMetadata"></a>

### SchemaIndexMetadata
SchemaIndexMetadata is the metadata for an index a schema owns on an object
outside its tables and materialized views.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema is the schema of the table or cluster the index is on. |
| table | [string](#string) |  | The table is the table or cluster the index is on. |
| index | [IndexMetadata](#bytebase-v1-IndexMetadata) |  | The index is the index itself. |






<a name="bytebase-v1-SchemaMetadata"></a>

### SchemaMetadata
SchemaMetadata is the metadata for schemas.
This is the concept of schema in Postgres, but it&#39;s a no-op for MySQL.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the schema name. It is an empty string for databases without such concept such as MySQL. |
| tables | [TableMetadata](#bytebase-v1-TableMetadata) | repeated | The tables is the list of tables in a schema. |
| external_tables | [ExternalTableMetadata](#bytebase-v1-ExternalTableMetadata) | repeated | The external_tables is the list of external tables in a schema. |
| views | [ViewMetadata](#bytebase-v1-ViewMetadata) | repeated | The views is the list of views in a schema. |
| functions | [FunctionMetadata](#bytebase-v1-FunctionMetadata) | repeated | The functions is the list of functions in a schema. |
| procedures | [ProcedureMetadata](#bytebase-v1-ProcedureMetadata) | repeated | The procedures is the list of procedures in a schema. |
| streams | [StreamMetadata](#bytebase-v1-StreamMetadata) | repeated | The streams is the list of streams in a schema, currently, only used for Snowflake. |
| tasks | [TaskMetadata](#bytebase-v1-TaskMetadata) | repeated | The routines is the list of routines in a schema, currently, only used for Snowflake. |
| materialized_views | [MaterializedViewMetadata](#bytebase-v1-MaterializedViewMetadata) | repeated | The materialized_views is the list of materialized views in a schema. |
| packages | [PackageMetadata](#bytebase-v1-PackageMetadata) | repeated | The packages is the list of packages in a schema. |
| owner | [string](#string) |  | The owner of the schema. |
| sequences | [SequenceMetadata](#bytebase-v1-SequenceMetadata) | repeated | The sequences is the list of sequences in a schema, sorted by name. |
| events | [EventMetadata](#bytebase-v1-EventMetadata) | repeated | The events is the list of scheduled events in a schema. |
| enum_types | [EnumTypeMetadata](#bytebase-v1-EnumTypeMetadata) | repeated | The enum_types is the list of user-defined enum types in a schema. |
| skip_dump | [bool](#bool) |  | Whether to skip this schema during schema dump operations. |
| comment | [string](#string) |  | The comment is the comment of a schema. |
| composite_types | [CompositeTypeMetadata](#bytebase-v1-CompositeTypeMetadata) | repeated | The composite_types is the list of user-defined composite types in a schema (PostgreSQL family, CREATE TYPE ... AS). Excludes table/view row types and derived types. |
| synonyms | [SynonymMetadata](#bytebase-v1-SynonymMetadata) | repeated | The synonyms is the list of synonyms in a schema: Oracle&#39;s private synonyms and SQL Server&#39;s synonyms. |
| collations | [CollationMetadata](#bytebase-v1-CollationMetadata) | repeated | The collations is the list of user-defined collations in a schema. PostgreSQL specific field. |
| range_types | [RangeTypeMetadata](#bytebase-v1-RangeTypeMetadata) | repeated | The range_types is the list of user-defined range types in a schema. PostgreSQL specific field. |
| other_indexes | [SchemaIndexMetadata](#bytebase-v1-SchemaIndexMetadata) | repeated | The other_indexes is the list of indexes the schema owns that are on none of its tables or materialized views, such as an index on another schema&#39;s table or a cluster index. Oracle specific field. |
| domains | [DomainMetadata](#bytebase-v1-DomainMetadata) | repeated | The domains is the list of domains in a schema. A column typed by a domain names the domain. PostgreSQL specific field. |
| user_defined_types | [UserDefinedTypeMetadata](#bytebase-v1-UserDefinedTypeMetadata) | repeated | The user_defined_types is the list of user-defined types in a schema: alias types and table types. A column or parameter of one names the type. SQL Server specific field. |
| other_objects | [ObjectMetadata](#bytebase-v1-ObjectMetadata) | repeated | The other_objects is the list of objects in a schema that no other list holds, such as a FILE FORMAT or MASKING POLICY of Snowflake, a ROW POLICY of ClickHouse, or a CHANGE STREAM, MODEL or PROPERTY GRAPH of Spanner. |
| kind | [string](#string) |  | The kind is TRANSIENT SCHEMA, or empty. Snowflake specific field. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, e.g. &#34;WITH MANAGED ACCESS&#34;. Snowflake specific field. |
| alters | [string](#string) | repeated | As TableMetadata.alters. Snowflake specific field. |






<a name="bytebase-v1-SearchDatabasesRequest"></a>

### SearchDatabasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of databases to return. The service may return fewer than this value. If unspecified, at most 10 databases will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `SearchDatabases` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `SearchDatabases` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter databases returned in the list. It supports the same fields and operators as `ListDatabasesRequest.filter`.

For example: project == &#34;projects/{project resource id}&#34; name.contains(&#34;database name&#34;) &amp;&amp; engine == &#34;POSTGRES&#34; |






<a name="bytebase-v1-SearchDatabasesResponse"></a>

### SearchDatabasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [Database](#bytebase-v1-Database) | repeated | The databases from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-SequenceMetadata"></a>

### SequenceMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of a sequence. |
| data_type | [string](#string) |  | The data type of a sequence. |
| start | [string](#string) |  | The start value of a sequence. |
| min_value | [string](#string) |  | The minimum value of a sequence. |
| max_value | [string](#string) |  | The maximum value of a sequence. |
| increment | [string](#string) |  | Increment value of a sequence. |
| cycle | [bool](#bool) |  | Cycle is whether the sequence cycles. |
| cache_size | [string](#string) |  | Cache size of a sequence. |
| last_value | [string](#string) |  | Last value of a sequence. |
| owner_table | [string](#string) |  | The owner table of the sequence. |
| owner_column | [string](#string) |  | The owner column of the sequence. |
| comment | [string](#string) |  | The comment describing the sequence. |
| skip_dump | [bool](#bool) |  | Whether to skip this sequence during schema dump operations. |
| order | [bool](#bool) |  | Whether the sequence orders its values (ORDER). Oracle specific field. |
| keep | [bool](#bool) |  | Whether the sequence keeps its values across a restart (KEEP). Oracle specific field. |
| scale | [bool](#bool) |  | Whether the sequence scales its values by session and shard (SCALE). Oracle specific field. |
| extend | [bool](#bool) |  | Whether a scaled sequence extends its values past MAXVALUE (SCALE EXTEND). Oracle specific field. |
| session | [bool](#bool) |  | Whether the sequence belongs to a session rather than to the schema (SESSION). Oracle specific field. |
| sharded | [bool](#bool) |  | Whether the sequence is sharded (SHARD). Oracle specific field. |
| unlogged | [bool](#bool) |  | Whether the sequence is UNLOGGED. PostgreSQL specific field. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, e.g. &#34;OPTIONS (sequence_kind=&#39;bit_reversed_positive&#39;)&#34; of Spanner, or &#34;PER NODE CACHE 16&#34; or &#34;VIRTUAL&#34; of CockroachDB. |






<a name="bytebase-v1-SpatialIndexConfig"></a>

### SpatialIndexConfig
SpatialIndexConfig defines the spatial index configuration for spatial databases.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| method | [string](#string) |  | Spatial indexing method (e.g., &#34;SPATIAL&#34;, &#34;R-TREE&#34;, &#34;GIST&#34;) |
| tessellation | [TessellationConfig](#bytebase-v1-TessellationConfig) |  | Tessellation configuration for grid-based spatial indexes |
| storage | [StorageConfig](#bytebase-v1-StorageConfig) |  | Storage and performance configuration |
| dimensional | [DimensionalConfig](#bytebase-v1-DimensionalConfig) |  | Dimensional configuration |
| engine_specific | [SpatialIndexConfig.EngineSpecificEntry](#bytebase-v1-SpatialIndexConfig-EngineSpecificEntry) | repeated | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |






<a name="bytebase-v1-SpatialIndexConfig-EngineSpecificEntry"></a>

### SpatialIndexConfig.EngineSpecificEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-StorageConfig"></a>

### StorageConfig
StorageConfig defines storage and performance parameters for spatial indexes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| fillfactor | [int32](#int32) |  | Fill factor percentage (1-100) |
| buffering | [string](#string) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| tablespace | [string](#string) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| work_tablespace | [string](#string) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| sdo_level | [int32](#int32) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| commit_interval | [int32](#int32) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |
| pad_index | [bool](#bool) |  | SQL Server specific parameters |
| sort_in_tempdb | [string](#string) |  | ON, OFF |
| online | [bool](#bool) |  |  |
| allow_row_locks | [bool](#bool) |  |  |
| allow_page_locks | [bool](#bool) |  |  |
| maxdop | [int32](#int32) |  |  |
| data_compression | [string](#string) |  | NONE, ROW, PAGE |
| drop_existing | [bool](#bool) |  | **Deprecated.** Not stored: no engine&#39;s sync reports it and no DDL uses it, so it is never returned and is ignored on input. |






<a name="bytebase-v1-StreamMetadata"></a>

### StreamMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a stream. |
| table_name | [string](#string) |  | The table_name is the name of the table/view that the stream is created on. |
| owner | [string](#string) |  | The owner of the stream. |
| comment | [string](#string) |  | The comment of the stream. |
| type | [StreamMetadata.Type](#bytebase-v1-StreamMetadata-Type) |  | The type of the stream. |
| stale | [bool](#bool) |  | Indicates whether the stream was last read before the `stale_after` time. |
| mode | [StreamMetadata.Mode](#bytebase-v1-StreamMetadata-Mode) |  | The mode of the stream. |
| definition | [string](#string) |  | **Deprecated.** The whole CREATE STREAM statement of a database that an older version synced. Empty otherwise: the other fields state the stream. |
| source_type | [string](#string) |  | The source_type is the kind of what the stream is on, e.g. &#34;Table&#34; or &#34;External Table&#34;. |
| alters | [string](#string) | repeated | As TableMetadata.alters. |






<a name="bytebase-v1-SyncDatabaseRequest"></a>

### SyncDatabaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database to sync. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |






<a name="bytebase-v1-SyncDatabaseResponse"></a>

### SyncDatabaseResponse







<a name="bytebase-v1-SynonymMetadata"></a>

### SynonymMetadata
SynonymMetadata is the metadata for a synonym.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a synonym. |
| target_schema | [string](#string) |  | The target_schema is the schema of the object a synonym stands for. |
| target_name | [string](#string) |  | The target_name is the name of the object a synonym stands for. |
| target_db_link | [string](#string) |  | The target_db_link is the database link through which the object is reached. Oracle specific field. |
| target_database | [string](#string) |  | The target_database is the database the object is in. SQL Server specific field. |
| target_server | [string](#string) |  | The target_server is the linked server the object is on. SQL Server specific field. |






<a name="bytebase-v1-SystemTimeMetadata"></a>

### SystemTimeMetadata
SystemTimeMetadata is a SQL Server table&#39;s PERIOD FOR SYSTEM_TIME and its
SYSTEM_VERSIONING. The history table is a table of its own.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start_column | [string](#string) |  | The period&#39;s start column, which the server generates AS ROW START. |
| end_column | [string](#string) |  | The period&#39;s end column, which the server generates AS ROW END. |
| system_versioning | [bool](#bool) |  | Whether SYSTEM_VERSIONING is ON. The history fields are empty when it is OFF. |
| history_schema | [string](#string) |  | The schema of the history table. |
| history_table | [string](#string) |  | The name of the history table. |
| history_retention_period | [string](#string) |  | The HISTORY_RETENTION_PERIOD as &#34;&lt;number&gt; &lt;unit&gt;&#34; with the unit DAY, WEEK, MONTH or YEAR. Empty for INFINITE. |






<a name="bytebase-v1-TableMetadata"></a>

### TableMetadata
TableMetadata is the metadata for tables.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a table. |
| columns | [ColumnMetadata](#bytebase-v1-ColumnMetadata) | repeated | The columns is the ordered list of columns in a table. |
| indexes | [IndexMetadata](#bytebase-v1-IndexMetadata) | repeated | The indexes is the list of indexes in a table. |
| engine | [string](#string) |  | The engine is the engine of a table. |
| collation | [string](#string) |  | The collation is the collation of a table. |
| charset | [string](#string) |  | The character set of table. |
| row_count | [int64](#int64) |  | The row_count is the estimated number of rows of a table. |
| data_size | [int64](#int64) |  | The data_size is the estimated data size of a table. |
| index_size | [int64](#int64) |  | The index_size is the estimated index size of a table. |
| data_free | [int64](#int64) |  | The data_free is the estimated free data size of a table. |
| create_options | [string](#string) |  | The create_options is what the MySQL family states after the columns, or the JSON that MongoDB, Elasticsearch, DynamoDB or Cosmos DB creates the collection, index, table or container with. |
| comment | [string](#string) |  | The comment is the comment of a table. |
| foreign_keys | [ForeignKeyMetadata](#bytebase-v1-ForeignKeyMetadata) | repeated | The foreign_keys is the list of foreign keys in a table. |
| partitions | [TablePartitionMetadata](#bytebase-v1-TablePartitionMetadata) | repeated | The partitions is the list of partitions in a table. |
| check_constraints | [CheckConstraintMetadata](#bytebase-v1-CheckConstraintMetadata) | repeated | The check_constraints is the list of check constraints in a table. |
| owner | [string](#string) |  | The owner of the table. |
| sorting_keys | [string](#string) | repeated | The sorting_keys is what the rows are sorted or clustered by, each key as SQL with its direction: ORDER BY of ClickHouse and StarRocks, CLUSTER BY of BigQuery, Databricks, Doris and Snowflake. |
| triggers | [TriggerMetadata](#bytebase-v1-TriggerMetadata) | repeated | The triggers is the list of triggers associated with the table. |
| skip_dump | [bool](#bool) |  | Whether to skip this table during schema dump operations. |
| sharding_info | [string](#string) |  | https://docs.pingcap.com/tidb/stable/information-schema-tables/ |
| primary_key_type | [string](#string) |  | https://docs.pingcap.com/tidb/stable/clustered-indexes/#clustered-indexes CLUSTERED or NONCLUSTERED. |
| rules | [RuleMetadata](#bytebase-v1-RuleMetadata) | repeated | The rules is the list of rules on a table. PostgreSQL specific field. |
| exclude_constraints | [ExcludeConstraintMetadata](#bytebase-v1-ExcludeConstraintMetadata) | repeated | The exclude_constraints is the list of EXCLUDE constraints in a table. PostgreSQL specific field. |
| column_groups | [string](#string) |  | The column_groups is the WITH COLUMN GROUP (...) specification, e.g. &#34;all columns, each column&#34;. OceanBase specific field. |
| global_temporary | [bool](#bool) |  | Whether the table is a GLOBAL TEMPORARY table. TiDB specific field. |
| on_commit | [string](#string) |  | The on_commit is the ON COMMIT clause of a global temporary table, e.g. &#34;DELETE ROWS&#34;. TiDB specific field. |
| placement_policy | [string](#string) |  | The placement_policy is the name of the table&#39;s PLACEMENT POLICY. TiDB specific field. |
| ttl_column | [string](#string) |  | The ttl_column is the column of the table&#39;s TTL clause. TiDB specific field. |
| ttl_interval | [string](#string) |  | The ttl_interval is the interval of the table&#39;s TTL clause. TiDB specific field. |
| ttl_enabled | [bool](#bool) |  | Whether TTL jobs run on the table (TTL_ENABLE). TiDB specific field. |
| ttl_job_interval | [string](#string) |  | The ttl_job_interval is the table&#39;s TTL_JOB_INTERVAL. TiDB specific field. |
| auto_id_cache | [int64](#int64) |  | The auto_id_cache is the table&#39;s AUTO_ID_CACHE. TiDB specific field. |
| pre_split_regions | [int32](#int32) |  | The pre_split_regions is the table&#39;s PRE_SPLIT_REGIONS. TiDB specific field. |
| tiflash_replica_count | [int32](#int32) |  | The tiflash_replica_count is the number of TiFlash replicas of the table. TiDB specific field. |
| tiflash_location_labels | [string](#string) | repeated | The tiflash_location_labels is the LOCATION LABELS of the table&#39;s TiFlash replicas. TiDB specific field. |
| tablespace | [string](#string) |  | The tablespace is the tablespace of a table. |
| has_materialized_view_log | [bool](#bool) | optional | Whether the table has a materialized view log. Unset when the engine does not report it. OceanBase specific field. |
| unlogged | [bool](#bool) |  | Whether the table is UNLOGGED. PostgreSQL specific field. |
| row_level_security | [bool](#bool) |  | Whether the table has ENABLE ROW LEVEL SECURITY. PostgreSQL and CockroachDB specific field. |
| force_row_level_security | [bool](#bool) |  | Whether the table has FORCE ROW LEVEL SECURITY. PostgreSQL and CockroachDB specific field. |
| policies | [PolicyMetadata](#bytebase-v1-PolicyMetadata) | repeated | The row-level security policies on the table. PostgreSQL and CockroachDB specific field. |
| application_period | [PeriodMetadata](#bytebase-v1-PeriodMetadata) |  | The application-time period of the table, PERIOD FOR name (start, end). MariaDB specific field. |
| system_time | [SystemTimeMetadata](#bytebase-v1-SystemTimeMetadata) |  | The table&#39;s PERIOD FOR SYSTEM_TIME and system versioning. Unset for a table without the period. SQL Server specific field. |
| data_compression | [string](#string) |  | The DATA_COMPRESSION of a heap (ROW or PAGE). Empty for NONE and for a table with a clustered index, which states its own. SQL Server specific field. |
| storage_parameters | [string](#string) | repeated | The storage_parameters are the table&#39;s storage parameters, each &#34;name=value&#34;, followed by its TOAST table&#39;s named &#34;toast.name&#34;. PostgreSQL and CockroachDB specific field. |
| column_families | [ColumnFamilyMetadata](#bytebase-v1-ColumnFamilyMetadata) | repeated | The column_families are the table&#39;s column families, in the order the table states them. Empty for a table with one family named primary. CockroachDB specific field. |
| inherits | [DependencyTable](#bytebase-v1-DependencyTable) | repeated | The inherits is the list of tables a table inherits from with INHERITS, in the order the table names them. PostgreSQL specific field. |
| kind | [string](#string) |  | The kind is the words between CREATE and the name when they are not TABLE, e.g. &#34;TRANSIENT TABLE&#34; of Snowflake or &#34;DICTIONARY&#34; of ClickHouse. |
| elements | [string](#string) | repeated | The elements is what stands beside the columns, keys and checks, e.g. &#34;PROJECTION p (SELECT a ORDER BY b)&#34;. ClickHouse specific field. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, each clause one entry that starts with its keywords, e.g. &#34;USING DELTA&#34; of Databricks or &#34;LOCALITY REGIONAL BY ROW&#34; of CockroachDB. |
| query | [string](#string) |  | The query is what follows AS, such as the query of a ClickHouse materialized view or a Snowflake dynamic table. |
| partition_by | [string](#string) |  | The partition_by is the clause that partitions the table, e.g. &#34;PARTITION BY RANGE(`d`)&#34;, where the partitions alone do not state it. |
| alters | [string](#string) | repeated | The alters is what an ALTER sets on the table, each as the statement writes it after the name, e.g. &#34;SET TAG S.T=&#39;v&#39;&#34; of Snowflake or &#34;READ ONLY&#34; of Oracle. |
| columns_omitted | [bool](#bool) |  | Whether the CREATE lists no columns, as they are those of an external catalog. Snowflake specific field. |






<a name="bytebase-v1-TablePartitionMetadata"></a>

### TablePartitionMetadata
TablePartitionMetadata is the metadata for table partitions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a table partition. |
| type | [TablePartitionMetadata.Type](#bytebase-v1-TablePartitionMetadata-Type) |  | The type of a table partition. |
| expression | [string](#string) |  | The expression is the expression of a table partition. For PostgreSQL, the expression is the text of {FOR VALUES partition_bound_spec}, see https://www.postgresql.org/docs/current/sql-createtable.html. For MySQL, the expression is the `expr` or `column_list` of the following syntax. PARTITION BY { [LINEAR] HASH(expr) | [LINEAR] KEY [ALGORITHM={1 | 2}] (column_list) | RANGE{(expr) | COLUMNS(column_list)} | LIST{(expr) | COLUMNS(column_list)} }. |
| value | [string](#string) |  | The value is the value of a table partition. For MySQL, the value is for RANGE and LIST partition types, - For a RANGE partition, it contains the value set in the partition&#39;s VALUES LESS THAN clause, which can be either an integer or MAXVALUE. - For a LIST partition, this column contains the values defined in the partition&#39;s VALUES IN clause, which is a list of comma-separated integer values. - For others, it&#39;s an empty string. |
| use_default | [string](#string) |  | The use_default is whether the users use the default partition, it stores the different value for different database engines. For MySQL, it&#39;s [INT] type, 0 means not use default partition, otherwise, it&#39;s equals to number in syntax [SUB]PARTITION {number}. |
| subpartitions | [TablePartitionMetadata](#bytebase-v1-TablePartitionMetadata) | repeated | The subpartitions is the list of subpartitions in a table partition. |
| indexes | [IndexMetadata](#bytebase-v1-IndexMetadata) | repeated |  |
| check_constraints | [CheckConstraintMetadata](#bytebase-v1-CheckConstraintMetadata) | repeated |  |
| exclude_constraints | [ExcludeConstraintMetadata](#bytebase-v1-ExcludeConstraintMetadata) | repeated |  |
| schema | [string](#string) |  | The schema is the schema a partition lives in, empty when the engine keeps every partition in its table&#39;s schema. |
| comment | [string](#string) |  | The comment is the comment of a partition. |
| split_size | [string](#string) |  | The split_size is the SIZE (&#39;...&#39;) of an OceanBase RANGE partition, e.g. &#34;2048MB&#34;. |
| auto_size | [string](#string) |  | The auto_size is the size of OceanBase PARTITION SIZE &lt;size&gt; PARTITIONS AUTO. |
| algorithm | [int32](#int32) |  | The algorithm is the KEY or LINEAR KEY partitioning algorithm, 1 or 2; 0 when unspecified. |
| interval_clause | [string](#string) |  | The interval_clause is the unexpanded TiDB RANGE INTERVAL (...) FIRST ... LAST ... clause. |
| template_subpartitions | [TablePartitionMetadata](#bytebase-v1-TablePartitionMetadata) | repeated | The template_subpartitions is the OceanBase SUBPARTITION TEMPLATE. It is set on the first partition of a table that keeps an explicit template. |
| tablespace | [string](#string) | optional | The tablespace is the tablespace a partition is explicitly assigned to. |
| storage_parameters | [string](#string) | repeated | The storage_parameters are the partition&#39;s storage parameters, as a table&#39;s. PostgreSQL specific field. |
| placement_policy | [string](#string) |  | The placement_policy is the name of the partition&#39;s PLACEMENT POLICY, empty when the partition follows its table&#39;s. TiDB specific field. |
| not_null_constraints | [NotNullConstraintMetadata](#bytebase-v1-NotNullConstraintMetadata) | repeated | The NOT NULL constraints of a partition. On a column the list leaves out, the partition holds its parent&#39;s NOT NULL constraint, if any, under the parent&#39;s name. PostgreSQL 18 and later. |
| clauses | [string](#string) | repeated | The clauses is what follows the partition where a statement adds it, e.g. &#34;LOCATION &#39;...&#39;&#34; of Hive or &#34;MAX_ROWS = n&#34; of MySQL and MariaDB. |
| alters | [string](#string) | repeated | The alters is how the partition&#39;s files differ from its table&#39;s, e.g. &#34;SET SERDEPROPERTIES (&#39;k&#39;=&#39;v&#39;)&#34; of Hive, or as TableMetadata.alters in PostgreSQL. |






<a name="bytebase-v1-TaskMetadata"></a>

### TaskMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a task. |
| id | [string](#string) |  | The id is the snowflake-generated id of a task. Example: 01ad32a0-1bb6-5e93-0000-000000000001 |
| owner | [string](#string) |  | The owner of the task. |
| comment | [string](#string) |  | The comment of the task. |
| warehouse | [string](#string) |  | The warehouse of the task. |
| schedule | [string](#string) |  | The schedule interval of the task. |
| predecessors | [string](#string) | repeated | The predecessor tasks of the task. |
| state | [TaskMetadata.State](#bytebase-v1-TaskMetadata-State) |  | The state of the task. |
| condition | [string](#string) |  | The condition of the task. |
| definition | [string](#string) |  | **Deprecated.** The whole CREATE TASK statement of a database that an older version synced. Empty otherwise: the other fields state the task. |
| body | [string](#string) |  | The SQL the task runs. Empty where the role may not read it. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, e.g. &#34;USER_TASK_TIMEOUT_MS=100000&#34;. |






<a name="bytebase-v1-TessellationConfig"></a>

### TessellationConfig
TessellationConfig defines tessellation parameters for spatial indexes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| scheme | [string](#string) |  | Tessellation scheme (e.g., &#34;GEOMETRY_GRID&#34;, &#34;GEOGRAPHY_GRID&#34;, &#34;GEOMETRY_AUTO_GRID&#34;) |
| grid_levels | [GridLevel](#bytebase-v1-GridLevel) | repeated | Grid levels and densities for multi-level tessellation |
| cells_per_object | [int32](#int32) |  | Number of cells per object (1-8192 for SQL Server) |
| bounding_box | [BoundingBox](#bytebase-v1-BoundingBox) |  | Bounding box for GEOMETRY tessellation (not used for GEOGRAPHY) |






<a name="bytebase-v1-TriggerMetadata"></a>

### TriggerMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of the trigger. |
| event | [string](#string) |  | The event is what fires the trigger, such as INSERT, or INSERT OR UPDATE OF a, b. |
| timing | [string](#string) |  | The timing is the timing of the trigger, such as BEFORE, AFTER. |
| body | [string](#string) |  | The body is what the trigger runs: its code, or &#34;EXECUTE FUNCTION f()&#34; in PostgreSQL and CockroachDB. For a PostgreSQL, CockroachDB, Oracle or SQL Server database that an older version synced, it is the whole CREATE TRIGGER statement, and the fields from level on are empty. |
| sql_mode | [string](#string) |  | The SQL mode setting for the trigger. |
| character_set_client | [string](#string) |  | The character set used by the client creating the trigger. |
| collation_connection | [string](#string) |  | The collation used for the connection when creating the trigger. |
| comment | [string](#string) |  | The comment describing the trigger. |
| skip_dump | [bool](#bool) |  | Whether to skip this trigger during schema dump operations. |
| disabled | [bool](#bool) |  | Whether the trigger is disabled and does not fire. |
| level | [string](#string) |  | The level is ROW or STATEMENT, for an engine that has both. |
| condition | [string](#string) |  | The condition is the condition of WHEN, without the parentheses. |
| referencing | [string](#string) |  | The referencing is the names of the old and new rows, e.g. &#34;OLD TABLE AS o&#34;. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, e.g. &#34;DEFERRABLE INITIALLY DEFERRED&#34; of PostgreSQL, &#34;FOLLOWS t&#34; of Oracle, or &#34;NOT FOR REPLICATION&#34; of SQL Server. |
| enable_mode | [string](#string) |  | The enable_mode is ALWAYS or REPLICA: whether the trigger also, or only, fires for replicated changes. Empty for any other trigger. PostgreSQL specific field. |
| firing_order | [string](#string) | repeated | The firing_order is the events the trigger fires first or last for, e.g. &#34;FIRST INSERT&#34;. SQL Server specific field. |






<a name="bytebase-v1-UpdateDatabaseRequest"></a>

### UpdateDatabaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| database | [Database](#bytebase-v1-Database) |  | The database to update.

The database&#39;s `name` field is used to identify the database to update. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |






<a name="bytebase-v1-UserDefinedTypeMetadata"></a>

### UserDefinedTypeMetadata
UserDefinedTypeMetadata is the metadata for a SQL Server user-defined type:
an alias type over a system type, or a table type, which has columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a type. |
| base_type | [string](#string) |  | The base_type is the system type an alias type is over, with its length, precision or scale, such as &#34;varchar(20)&#34;. |
| nullable | [bool](#bool) |  | Whether an alias type allows NULL. A column of the type that states neither NULL nor NOT NULL takes it. |
| columns | [ColumnMetadata](#bytebase-v1-ColumnMetadata) | repeated | The columns is the ordered list of a table type&#39;s columns. Their defaults have no names. |
| indexes | [IndexMetadata](#bytebase-v1-IndexMetadata) | repeated | The indexes is the list of a table type&#39;s indexes, its primary key and unique constraints among them, which have no names. |
| check_constraints | [CheckConstraintMetadata](#bytebase-v1-CheckConstraintMetadata) | repeated | The check_constraints is the list of a table type&#39;s check constraints, which have no names. |






<a name="bytebase-v1-ViewMetadata"></a>

### ViewMetadata
ViewMetadata is the metadata for views.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name is the name of a view. |
| definition | [string](#string) |  | The definition is the query of a view. Empty for a MongoDB view, whose pipeline is in mongodb. For a SQL Server database that an older version synced, it is the whole CREATE VIEW statement. |
| comment | [string](#string) |  | The comment is the comment of a view. |
| dependency_columns | [DependencyColumn](#bytebase-v1-DependencyColumn) | repeated | The dependency_columns is the list of dependency columns of a view. |
| columns | [ColumnMetadata](#bytebase-v1-ColumnMetadata) | repeated | The columns is the ordered list of columns in a table. |
| triggers | [TriggerMetadata](#bytebase-v1-TriggerMetadata) | repeated | The triggers is the list of triggers in a view. |
| skip_dump | [bool](#bool) |  |  |
| rules | [RuleMetadata](#bytebase-v1-RuleMetadata) | repeated | The rules is the list of rules on a view. PostgreSQL specific field. |
| algorithm | [string](#string) |  | The algorithm is the view&#39;s ALGORITHM: MERGE or TEMPTABLE, or empty for the default, UNDEFINED. |
| sql_security | [string](#string) |  | The sql_security is whose rights the view reads with, e.g. &#34;INVOKER&#34;. Empty for the default of the MySQL family and PostgreSQL, DEFINER. |
| check_option | [string](#string) |  | The check_option is the view&#39;s WITH CHECK OPTION: LOCAL, CASCADED, or empty. |
| indexes | [IndexMetadata](#bytebase-v1-IndexMetadata) | repeated | The indexes is the list of indexes on a view. SQL Server specific field. |
| lists_columns | [bool](#bool) |  | Whether the CREATE lists the names of the view&#39;s columns. SQL Server specific field. |
| mongodb | [MongoDBViewMetadata](#bytebase-v1-MongoDBViewMetadata) |  | The mongodb is what a MongoDB view runs. |
| clauses | [string](#string) | repeated | The clauses is what the CREATE states beyond the other fields, e.g. &#34;WITH SCHEMABINDING&#34; of SQL Server. |
| kind | [string](#string) |  | The kind is the words between CREATE and the name when they are not VIEW, e.g. &#34;SECURE VIEW&#34;. Snowflake specific field. |
| alters | [string](#string) | repeated | As TableMetadata.alters. Snowflake specific field. |
| sql_mode | [string](#string) |  | The sql_mode is what SET turns off before the CREATE, e.g. &#34;QUOTED_IDENTIFIER OFF&#34;. SQL Server specific field. |





 


<a name="bytebase-v1-ColumnMetadata-IdentityGeneration"></a>

### ColumnMetadata.IdentityGeneration


| Name | Number | Description |
| ---- | ------ | ----------- |
| IDENTITY_GENERATION_UNSPECIFIED | 0 |  |
| ALWAYS | 1 |  |
| BY_DEFAULT | 2 |  |



<a name="bytebase-v1-EventMetadata-Status"></a>

### EventMetadata.Status


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 |  |
| ENABLED | 1 |  |
| DISABLED | 2 |  |
| REPLICA_DISABLED | 3 | Runs on the source and not on this replica (DISABLE ON SLAVE). |



<a name="bytebase-v1-GenerationMetadata-Type"></a>

### GenerationMetadata.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| VIRTUAL | 1 |  |
| STORED | 2 |  |



<a name="bytebase-v1-GetDatabaseSDLSchemaRequest-SDLFormat"></a>

### GetDatabaseSDLSchemaRequest.SDLFormat
SDLFormat specifies the output format for SDL schema.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SDL_FORMAT_UNSPECIFIED | 0 | Unspecified format. Defaults to SINGLE_FILE. |
| SINGLE_FILE | 1 | Single file format: returns the complete SDL schema as a single file. |
| MULTI_FILE | 2 | Multi-file format: returns the SDL schema as a ZIP archive containing multiple files organized by schema objects (tables, views, functions, etc.). |



<a name="bytebase-v1-GetSchemaStringRequest-ObjectType"></a>

### GetSchemaStringRequest.ObjectType


| Name | Number | Description |
| ---- | ------ | ----------- |
| OBJECT_TYPE_UNSPECIFIED | 0 |  |
| DATABASE | 1 |  |
| SCHEMA | 2 |  |
| TABLE | 3 |  |
| VIEW | 4 |  |
| MATERIALIZED_VIEW | 5 |  |
| FUNCTION | 6 |  |
| PROCEDURE | 7 |  |
| SEQUENCE | 8 |  |



<a name="bytebase-v1-StreamMetadata-Mode"></a>

### StreamMetadata.Mode


| Name | Number | Description |
| ---- | ------ | ----------- |
| MODE_UNSPECIFIED | 0 |  |
| DEFAULT | 1 |  |
| APPEND_ONLY | 2 |  |
| INSERT_ONLY | 3 |  |



<a name="bytebase-v1-StreamMetadata-Type"></a>

### StreamMetadata.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| DELTA | 1 |  |



<a name="bytebase-v1-SyncStatus"></a>

### SyncStatus
SyncStatus is the status of the database sync operation.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SYNC_STATUS_UNSPECIFIED | 0 |  |
| OK | 1 | The database was synced successfully. |
| FAILED | 2 | The database sync failed. |



<a name="bytebase-v1-TablePartitionMetadata-Type"></a>

### TablePartitionMetadata.Type
Type is the type of a table partition, some database engines may not
support all types. Only avilable for the following database engines now:
MySQL: RANGE, RANGE COLUMNS, LIST, LIST COLUMNS, HASH, LINEAR HASH, KEY,
LINEAR_KEY
(https://dev.mysql.com/doc/refman/8.0/en/partitioning-types.html) TiDB:
RANGE, RANGE COLUMNS, LIST, LIST COLUMNS, HASH, KEY PostgreSQL: RANGE,
LIST, HASH (https://www.postgresql.org/docs/current/ddl-partitioning.html)

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| RANGE | 1 |  |
| RANGE_COLUMNS | 2 |  |
| LIST | 3 |  |
| LIST_COLUMNS | 4 |  |
| HASH | 5 |  |
| LINEAR_HASH | 6 |  |
| KEY | 7 |  |
| LINEAR_KEY | 8 |  |
| SYSTEM_TIME | 9 | PARTITION BY SYSTEM_TIME. MariaDB specific value. |



<a name="bytebase-v1-TaskMetadata-State"></a>

### TaskMetadata.State


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATE_UNSPECIFIED | 0 |  |
| STARTED | 1 |  |
| SUSPENDED | 2 |  |


 

 


<a name="bytebase-v1-DatabaseService"></a>

### DatabaseService
DatabaseService manages databases and their schemas.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetDatabase | [GetDatabaseRequest](#bytebase-v1-GetDatabaseRequest) | [Database](#bytebase-v1-Database) | Retrieves a database by name. Permissions required: bb.databases.get |
| BatchGetDatabases | [BatchGetDatabasesRequest](#bytebase-v1-BatchGetDatabasesRequest) | [BatchGetDatabasesResponse](#bytebase-v1-BatchGetDatabasesResponse) | Retrieves multiple databases by their names. One resource per requested name, in request order. The first name that does not resolve fails the whole call (AIP-231: no partial response). Permissions required: bb.databases.get (on each named database&#39;s project) |
| ListDatabases | [ListDatabasesRequest](#bytebase-v1-ListDatabasesRequest) | [ListDatabasesResponse](#bytebase-v1-ListDatabasesResponse) | Lists databases in a project, instance, or workspace. Permissions required: bb.databases.list (for project or workspace parent), or bb.instances.get (for instance parent) |
| SearchDatabases | [SearchDatabasesRequest](#bytebase-v1-SearchDatabasesRequest) | [SearchDatabasesResponse](#bytebase-v1-SearchDatabasesResponse) | Searches for databases in every active project where the caller has the bb.databases.get permission, filtered by the specified filter. Permissions required: bb.databases.get (checked in each project) |
| UpdateDatabase | [UpdateDatabaseRequest](#bytebase-v1-UpdateDatabaseRequest) | [Database](#bytebase-v1-Database) | Updates database properties such as labels and project assignment. Permissions required: bb.databases.update |
| BatchUpdateDatabases | [BatchUpdateDatabasesRequest](#bytebase-v1-BatchUpdateDatabasesRequest) | [BatchUpdateDatabasesResponse](#bytebase-v1-BatchUpdateDatabasesResponse) | Updates multiple databases in a single batch operation. Permissions required: bb.databases.update |
| SyncDatabase | [SyncDatabaseRequest](#bytebase-v1-SyncDatabaseRequest) | [SyncDatabaseResponse](#bytebase-v1-SyncDatabaseResponse) | Synchronizes database schema from the instance. Permissions required: bb.databases.sync |
| BatchSyncDatabases | [BatchSyncDatabasesRequest](#bytebase-v1-BatchSyncDatabasesRequest) | [BatchSyncDatabasesResponse](#bytebase-v1-BatchSyncDatabasesResponse) | Synchronizes multiple databases in a single batch operation. Permissions required: bb.databases.sync |
| GetDatabaseMetadata | [GetDatabaseMetadataRequest](#bytebase-v1-GetDatabaseMetadataRequest) | [DatabaseMetadata](#bytebase-v1-DatabaseMetadata) | Retrieves database metadata including tables, columns, and indexes. Permissions required: bb.databases.getSchema |
| GetDatabaseSchema | [GetDatabaseSchemaRequest](#bytebase-v1-GetDatabaseSchemaRequest) | [DatabaseSchema](#bytebase-v1-DatabaseSchema) | Retrieves database schema as DDL statements. Permissions required: bb.databases.getSchema |
| GetDatabaseSDLSchema | [GetDatabaseSDLSchemaRequest](#bytebase-v1-GetDatabaseSDLSchemaRequest) | [DatabaseSDLSchema](#bytebase-v1-DatabaseSDLSchema) | Retrieves database schema in SDL (Schema Definition Language) format. Permissions required: bb.databases.getSchema |
| DiffSchema | [DiffSchemaRequest](#bytebase-v1-DiffSchemaRequest) | [DiffSchemaResponse](#bytebase-v1-DiffSchemaResponse) | Compares and generates migration statements between two schemas. Permissions required: bb.databases.get |
| DiffMetadata | [DiffMetadataRequest](#bytebase-v1-DiffMetadataRequest) | [DiffMetadataResponse](#bytebase-v1-DiffMetadataResponse) | Generates migration statements from the database&#39;s current schema to the given target metadata. Permissions required: bb.databases.diffMetadata |
| GetSchemaString | [GetSchemaStringRequest](#bytebase-v1-GetSchemaStringRequest) | [GetSchemaStringResponse](#bytebase-v1-GetSchemaStringResponse) | Generates schema DDL for a database object. Permissions required: bb.databases.getSchema |

 



<a name="v1_group_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/group_service.proto



<a name="bytebase-v1-BatchGetGroupsRequest"></a>

### BatchGetGroupsRequest
Request message for batch getting groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| names | [string](#string) | repeated | The group names to retrieve. Format: groups/{email} |






<a name="bytebase-v1-BatchGetGroupsResponse"></a>

### BatchGetGroupsResponse
Response message for batch getting groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| groups | [Group](#bytebase-v1-Group) | repeated | One group per requested name, in the same order as `names`. |






<a name="bytebase-v1-CreateGroupRequest"></a>

### CreateGroupRequest
Request message for creating a group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group | [Group](#bytebase-v1-Group) |  | The group to create. |
| group_email | [string](#string) |  | The email to use for the group, which will become the final component of the group&#39;s resource name. |






<a name="bytebase-v1-DeleteGroupRequest"></a>

### DeleteGroupRequest
Request message for deleting a group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the group to delete. Format: groups/{email} |






<a name="bytebase-v1-GetGroupRequest"></a>

### GetGroupRequest
Request message for getting a group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the group to retrieve. Format: groups/{email} |






<a name="bytebase-v1-Group"></a>

### Group
A group of users within the workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the group to retrieve. Format: groups/{group}, the group should be email or uuid. |
| title | [string](#string) |  | The display title of the group. |
| description | [string](#string) |  | The description of the group. |
| members | [GroupMember](#bytebase-v1-GroupMember) | repeated | The members of the group. |
| source | [string](#string) |  | The source system where the group originated (e.g., Entra ID for SCIM sync). |
| email | [string](#string) |  | The unique email for the group. |






<a name="bytebase-v1-GroupMember"></a>

### GroupMember
A member of a group with a role.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| member | [string](#string) |  | Member is the principal who belong to this group.

Format: users/hello@world.com |
| role | [GroupMember.Role](#bytebase-v1-GroupMember-Role) |  | The member&#39;s role in the group. |






<a name="bytebase-v1-ListGroupsRequest"></a>

### ListGroupsRequest
Request message for listing groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of groups to return. The service may return fewer than this value. If unspecified, at most 10 groups will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListGroups` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListGroups` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter groups returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - name: the group full name in &#34;groups/{email}&#34; or &#34;groups/{id}&#34; format, support &#34;in [xx]&#34; operator. - title: the group title, support &#34;==&#34; and &#34;.contains()&#34; operator. - email: the group email, support &#34;==&#34; and &#34;.contains()&#34; operator. - project: the project full name in &#34;projects/{id}&#34; format, support &#34;==&#34; operator.

For example: name in [&#34;groups/dba@bytebase.com&#34;, &#34;groups/{id}&#34;] title == &#34;dba&#34; email == &#34;dba@bytebase.com&#34; title.contains(&#34;dba&#34;) email.contains(&#34;dba&#34;) project == &#34;projects/sample-project&#34; You can combine filter conditions like: title.contains(&#34;dba&#34;) || email.contains(&#34;dba&#34;) |






<a name="bytebase-v1-ListGroupsResponse"></a>

### ListGroupsResponse
Response message for listing groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| groups | [Group](#bytebase-v1-Group) | repeated | The groups from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-SearchGroupsRequest"></a>

### SearchGroupsRequest
Request message for searching groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of groups to return. The service may return fewer than this value. If unspecified, at most 10 groups will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `SearchGroups` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `SearchGroups` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter groups returned in the search. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - name: the group full name in &#34;groups/{email}&#34; or &#34;groups/{id}&#34; format, support &#34;in [xx]&#34; operator. - title: the group title, support &#34;==&#34; and &#34;.contains()&#34; operator. - email: the group email, support &#34;==&#34; and &#34;.contains()&#34; operator. - project: the project full name in &#34;projects/{id}&#34; format, support &#34;==&#34; operator.

For example: name in [&#34;groups/dba@bytebase.com&#34;, &#34;groups/{id}&#34;] title == &#34;dba&#34; email == &#34;dba@bytebase.com&#34; title.contains(&#34;dba&#34;) email.contains(&#34;dba&#34;) project == &#34;projects/sample-project&#34; You can combine filter conditions like: title.contains(&#34;dba&#34;) || email.contains(&#34;dba&#34;) |






<a name="bytebase-v1-SearchGroupsResponse"></a>

### SearchGroupsResponse
Response message for searching groups.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| groups | [Group](#bytebase-v1-Group) | repeated | The groups from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-UpdateGroupRequest"></a>

### UpdateGroupRequest
Request message for updating a group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group | [Group](#bytebase-v1-Group) |  | The group to update.

The group&#39;s `name` field is used to identify the group to update. Format: groups/{email} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the group is not found, a new group will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-GroupMember-Role"></a>

### GroupMember.Role
The role of a group member.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ROLE_UNSPECIFIED | 0 | Unspecified role. |
| OWNER | 1 | Group owner. |
| MEMBER | 2 | Group member. |


 

 


<a name="bytebase-v1-GroupService"></a>

### GroupService
GroupService manages user groups for organizing users and permissions.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetGroup | [GetGroupRequest](#bytebase-v1-GetGroupRequest) | [Group](#bytebase-v1-Group) | Gets a group by name. Group members or users with bb.groups.get permission can get the group. Permissions required: bb.groups.get OR caller is the group member |
| BatchGetGroups | [BatchGetGroupsRequest](#bytebase-v1-BatchGetGroupsRequest) | [BatchGetGroupsResponse](#bytebase-v1-BatchGetGroupsResponse) | Gets multiple groups in a single request. Group members or users with bb.groups.get permission can get the group. One resource per requested name, in request order. The first name that does not resolve fails the whole call (AIP-231: no partial response). Permissions required: bb.groups.get OR caller is the group member |
| ListGroups | [ListGroupsRequest](#bytebase-v1-ListGroupsRequest) | [ListGroupsResponse](#bytebase-v1-ListGroupsResponse) | Lists all groups in the workspace. Permissions required: bb.groups.list |
| SearchGroups | [SearchGroupsRequest](#bytebase-v1-SearchGroupsRequest) | [SearchGroupsResponse](#bytebase-v1-SearchGroupsResponse) | Searches the groups the caller can read: every group with the bb.groups.get permission, otherwise the groups the caller is a member of. A group the caller cannot read is left out, as if it did not exist. Permissions required: bb.groups.get OR caller is the group member |
| CreateGroup | [CreateGroupRequest](#bytebase-v1-CreateGroupRequest) | [Group](#bytebase-v1-Group) | Creates a new group. Permissions required: bb.groups.create |
| UpdateGroup | [UpdateGroupRequest](#bytebase-v1-UpdateGroupRequest) | [Group](#bytebase-v1-Group) | Updates a group. Group owners or users with bb.groups.update permission can update. Permissions required: bb.groups.update OR caller is group owner When allow_missing=true, also requires: bb.groups.create |
| DeleteGroup | [DeleteGroupRequest](#bytebase-v1-DeleteGroupRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a group. Group owners or users with bb.groups.delete permission can delete. Permissions required: bb.groups.delete OR caller is group owner |

 



<a name="v1_org_policy_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/org_policy_service.proto



<a name="bytebase-v1-CreatePolicyRequest"></a>

### CreatePolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource where this instance will be created. Workspace resource name: workspaces/{workspace-id}. Environment resource name: environments/environment-id. |
| policy | [Policy](#bytebase-v1-Policy) |  | The policy to create. |
| type | [PolicyType](#bytebase-v1-PolicyType) |  | The type of policy to create. |






<a name="bytebase-v1-DeletePolicyRequest"></a>

### DeletePolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The policy&#39;s `name` field is used to identify the instance to update. Format: {resource name}/policies/{policy type} Workspace resource name: workspaces/{workspace-id}. Environment resource name: environments/environment-id. |






<a name="bytebase-v1-GetPolicyRequest"></a>

### GetPolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the policy to retrieve. Format: {resource type}/{resource id}/policies/{policy type} |






<a name="bytebase-v1-ListPoliciesRequest"></a>

### ListPoliciesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent, which owns this collection of policies. Format: {resource type}/{resource id} |
| policy_type | [PolicyType](#bytebase-v1-PolicyType) | optional | Filter by specific policy type. |
| show_deleted | [bool](#bool) |  | Show deleted policies if specified. |






<a name="bytebase-v1-ListPoliciesResponse"></a>

### ListPoliciesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| policies | [Policy](#bytebase-v1-Policy) | repeated | The policies from the specified request. |






<a name="bytebase-v1-MaskingExemptionPolicy"></a>

### MaskingExemptionPolicy
MaskingExemptionPolicy is the allowlist of users who can access sensitive data.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| exemptions | [MaskingExemptionPolicy.Exemption](#bytebase-v1-MaskingExemptionPolicy-Exemption) | repeated |  |






<a name="bytebase-v1-MaskingExemptionPolicy-Exemption"></a>

### MaskingExemptionPolicy.Exemption



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| members | [string](#string) | repeated | Specifies the principals who are exempt from masking. For users, the member should be: user:{email} For groups, the member should be: group:{email} For service accounts, the member should be: serviceAccount:{email} For workload identities, the member should be: workloadIdentity:{email} |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition that is associated with this exception policy instance. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec If the condition is empty, means the user can access all databases without expiration.

The condition must evaluate to a bool.

Support variables: resource.instance_id: the instance resource id. resource.database_name: the database name. resource.schema_name: the schema name. resource.table_name: the table name. resource.column_name: the column name. resource.semantic_type: the column semantic type id. resource.classification_level: the classification level (integer). request.time: the request time, compared against a timestamp to set an expiration.

Supported operations: ==, !=: the value equals or not equals the target. in: the value matches one of the targets. &lt;, &lt;=, &gt;, &gt;=: numeric or timestamp comparison (classification_level and request.time). &amp;&amp;, ||, !: combine conditions. String helpers such as startsWith, endsWith, contains, matches, and the CEL strings extension.

For example: resource.instance_id == &#34;local&#34; &amp;&amp; resource.database_name == &#34;employee&#34; &amp;&amp; request.time &lt; timestamp(&#34;2025-04-30T11:10:39.000Z&#34;) resource.semantic_type in [&#34;bb.email&#34;, &#34;bb.phone&#34;] &amp;&amp; resource.classification_level &gt;= 3 resource.instance_id == &#34;local&#34; &amp;&amp; resource.table_name.startsWith(&#34;user_&#34;) |






<a name="bytebase-v1-MaskingRulePolicy"></a>

### MaskingRulePolicy
Policy for configuring data masking rules.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rules | [MaskingRulePolicy.MaskingRule](#bytebase-v1-MaskingRulePolicy-MaskingRule) | repeated | The list of masking rules. |






<a name="bytebase-v1-MaskingRulePolicy-MaskingRule"></a>

### MaskingRulePolicy.MaskingRule
A rule that defines when and how to mask data.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | A unique identifier for the rule in UUID format. |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition for the masking rule. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Support variables: resource.environment_id: the environment resource id. resource.project_id: the project resource id. resource.instance_id: the instance resource id. resource.database_name: the database name. resource.schema_name: the schema name. resource.table_name: the table name. resource.column_name: the column name. resource.semantic_type: the column semantic type id. resource.classification_level: the classification level (integer).

Each variable support following operations: ==: the value equals the target. !=: the value not equals the target. in: the value matches one of the targets. !(in): the value not matches any of the targets. &lt;, &lt;=, &gt;, &gt;=: numeric comparison (classification_level only).

For example: resource.environment_id == &#34;test&#34; &amp;&amp; resource.project_id == &#34;sample-project&#34; resource.instance_id == &#34;sample-instance&#34; &amp;&amp; resource.database_name == &#34;employee&#34; &amp;&amp; resource.table_name in [&#34;table1&#34;, &#34;table2&#34;] resource.environment_id != &#34;test&#34; || !(resource.project_id in [&#34;poject1&#34;, &#34;prject2&#34;]) resource.instance_id == &#34;sample-instance&#34; &amp;&amp; (resource.database_name == &#34;db1&#34; || resource.database_name == &#34;db2&#34;) |
| semantic_type | [string](#string) |  | **Deprecated.** Deprecated: use algorithm instead. Retained for backward compatibility. |
| algorithm | [Algorithm](#bytebase-v1-Algorithm) |  | The algorithm applied when condition matches. |






<a name="bytebase-v1-Policy"></a>

### Policy



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the policy. Format: {resource name}/policies/{policy type} Workspace resource name: workspaces/{workspace-id}. Environment resource name: environments/environment-id. |
| inherit_from_parent | [bool](#bool) |  | Whether this policy inherits from its parent resource. |
| type | [PolicyType](#bytebase-v1-PolicyType) |  | The type of policy. |
| rollout_policy | [RolloutPolicy](#bytebase-v1-RolloutPolicy) |  |  |
| masking_rule_policy | [MaskingRulePolicy](#bytebase-v1-MaskingRulePolicy) |  |  |
| masking_exemption_policy | [MaskingExemptionPolicy](#bytebase-v1-MaskingExemptionPolicy) |  |  |
| tag_policy | [TagPolicy](#bytebase-v1-TagPolicy) |  |  |
| query_data_policy | [QueryDataPolicy](#bytebase-v1-QueryDataPolicy) |  |  |
| review_rule_policy | [ReviewRulePolicy](#bytebase-v1-ReviewRulePolicy) |  |  |
| review_ai_policy | [ReviewAIPolicy](#bytebase-v1-ReviewAIPolicy) |  |  |
| enforce | [bool](#bool) |  | Whether the policy is enforced. |
| resource_type | [PolicyResourceType](#bytebase-v1-PolicyResourceType) |  | The resource type for the policy. |






<a name="bytebase-v1-QueryDataPolicy"></a>

### QueryDataPolicy
QueryDataPolicy is the policy configuration for querying data in the SQL Editor.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| maximum_result_rows | [int32](#int32) |  | Support both project-level and workspace-level. The maximum number of rows to return in the SQL editor. The default value &lt;= 0, means no limit. |
| disable_export | [bool](#bool) |  | **Deprecated.** Deprecated: export is controlled by the bb.sql.export permission. Always false; setting it to true is rejected. |
| disable_copy_data | [bool](#bool) |  | workspace-level policy Disable copying query results in the SQL editor. |
| allow_admin_data_source | [bool](#bool) |  | workspace-level policy Allow using the admin data source to query in the SQL editor. If true, users can select the admin data source or read-only data source If false, 1. when read-only data source is configured, users&#39;re force to use the read-only data source 2. otherwise fallback to use the admin data source. |
| disable_download | [bool](#bool) |  | workspace-level policy Hide the Download export destination in the SQL Editor. Exports can still go to a configured storage destination such as SharePoint. The Export API does not check this setting. |






<a name="bytebase-v1-ReviewAIPolicy"></a>

### ReviewAIPolicy
Natural-language policy for the AI review. Unlike the review rule policy,
both levels apply: the workspace policy and the project policy both reach
the reviewer, and the project policy wins where they conflict.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) |  | The policy text. Must not be blank, at most 64 KiB. |






<a name="bytebase-v1-ReviewRulePolicy"></a>

### ReviewRulePolicy
Standard review rule policy: the rules switched on. The nearest policy
wins: a project&#39;s own policy applies as is; a project without one uses
the workspace policy; with neither, every rule is on. Getting the policy
of a project without its own is NOT_FOUND; getting the workspace&#39;s when it
has none returns every rule on.

SYNTAX gates the rest: the other rules judge only SQL that parses, so a
list without SYNTAX switches every rule off.

A saved list is explicit, so a rule added to the standard set in a later
release is appended to every saved policy by a data migration in that
release.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rules | [ReviewRuleType](#bytebase-v1-ReviewRuleType) | repeated | The rules switched on. Unknown or unspecified values are rejected. |






<a name="bytebase-v1-RolloutPolicy"></a>

### RolloutPolicy
Rollout policy configuration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| automatic | [bool](#bool) |  | Whether the environment&#39;s rollout tasks start on their own, with no one running them. |
| roles | [string](#string) | repeated | Who can run, skip or cancel the environment&#39;s rollout tasks; WORKSPACE_APPROVAL sets approvers. Anyone with bb.taskRuns.create can too. |






<a name="bytebase-v1-TagPolicy"></a>

### TagPolicy
Policy for tagging resources with metadata.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tags | [TagPolicy.TagsEntry](#bytebase-v1-TagPolicy-TagsEntry) | repeated | tags is the key - value map for resources. for example, the environment resource can have the sql review config tag, like &#34;bb.tag.review_config&#34;: &#34;reviewConfigs/{review config resource id}&#34; |






<a name="bytebase-v1-TagPolicy-TagsEntry"></a>

### TagPolicy.TagsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-UpdatePolicyRequest"></a>

### UpdatePolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| policy | [Policy](#bytebase-v1-Policy) |  | The policy to update.

The policy&#39;s `name` field is used to identify the instance to update. Format: {resource name}/policies/{policy type} Workspace resource name: workspaces/{workspace-id}. Environment resource name: environments/environment-id. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the policy is not found, a new policy will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-PolicyResourceType"></a>

### PolicyResourceType
The resource type that a policy can be attached to.

| Name | Number | Description |
| ---- | ------ | ----------- |
| RESOURCE_TYPE_UNSPECIFIED | 0 | Unspecified resource type. |
| WORKSPACE | 1 | Workspace-level policy. |
| ENVIRONMENT | 2 | Environment-level policy. |
| PROJECT | 3 | Project-level policy. |



<a name="bytebase-v1-PolicyType"></a>

### PolicyType
The type of organizational policy.

| Name | Number | Description |
| ---- | ------ | ----------- |
| POLICY_TYPE_UNSPECIFIED | 0 | Unspecified policy type. |
| MASKING_RULE | 1 | Data masking rule policy. |
| MASKING_EXEMPTION | 2 | Data masking exemption policy. |
| ROLLOUT_POLICY | 3 | Rollout deployment policy. |
| TAG | 4 | Resource tag policy. |
| DATA_QUERY | 6 | Query data access policy. |
| REVIEW_RULE | 7 | Standard review rule switch. Allowed on WORKSPACE and PROJECT. |
| REVIEW_AI | 8 | Natural-language policy for the AI review. Allowed on WORKSPACE and PROJECT. |


 

 


<a name="bytebase-v1-OrgPolicyService"></a>

### OrgPolicyService
OrgPolicyService manages organizational policies at various resource levels.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetPolicy | [GetPolicyRequest](#bytebase-v1-GetPolicyRequest) | [Policy](#bytebase-v1-Policy) | Retrieves a policy by name. Permissions required: bb.policies.get |
| ListPolicies | [ListPoliciesRequest](#bytebase-v1-ListPoliciesRequest) | [ListPoliciesResponse](#bytebase-v1-ListPoliciesResponse) | Lists policies at a specified resource level. Permissions required: bb.policies.list |
| CreatePolicy | [CreatePolicyRequest](#bytebase-v1-CreatePolicyRequest) | [Policy](#bytebase-v1-Policy) | Creates a new organizational policy. Permissions required: bb.policies.create |
| UpdatePolicy | [UpdatePolicyRequest](#bytebase-v1-UpdatePolicyRequest) | [Policy](#bytebase-v1-Policy) | Updates an existing organizational policy. Permissions required: bb.policies.update |
| DeletePolicy | [DeletePolicyRequest](#bytebase-v1-DeletePolicyRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes an organizational policy. Permissions required: bb.policies.delete |

 



<a name="v1_project_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/project_service.proto



<a name="bytebase-v1-Activity"></a>

### Activity
Activity types for webhook notifications.






<a name="bytebase-v1-AddWebhookRequest"></a>

### AddWebhookRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project | [string](#string) |  | The name of the project to add the webhook to. Format: projects/{project} |
| webhook | [Webhook](#bytebase-v1-Webhook) |  | The webhook to add. |






<a name="bytebase-v1-BatchDeleteProjectsRequest"></a>

### BatchDeleteProjectsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| names | [string](#string) | repeated | The names of the projects to delete. Format: projects/{project} |
| purge | [bool](#bool) |  | If set to true, permanently purge the soft-deleted projects and all related resources. This operation is irreversible. Following AIP-165, this should only be used for administrative cleanup of old soft-deleted projects. All projects must already be soft-deleted for this to work. When purge=true, all databases will be moved to the default project before deletion. When purge=false (soft delete/archive), the projects and their databases/issues remain unchanged. |






<a name="bytebase-v1-BatchGetProjectsRequest"></a>

### BatchGetProjectsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| names | [string](#string) | repeated | The names of projects to retrieve. Format: projects/{project} |






<a name="bytebase-v1-BatchGetProjectsResponse"></a>

### BatchGetProjectsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| projects | [Project](#bytebase-v1-Project) | repeated | One project per requested name, in the same order as `names`. |






<a name="bytebase-v1-CreateProjectRequest"></a>

### CreateProjectRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project | [Project](#bytebase-v1-Project) |  | The project to create. |
| project_id | [string](#string) |  | The ID to use for the project, which will become the final component of the project&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z][0-9]-/. |






<a name="bytebase-v1-DeleteProjectRequest"></a>

### DeleteProjectRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the project to delete. Format: projects/{project} |
| purge | [bool](#bool) |  | If set to true, permanently purge the soft-deleted project and all related resources. This operation is irreversible. Following AIP-165, this should only be used for administrative cleanup of old soft-deleted projects. The project must already be soft-deleted for this to work. When purge=true, all databases will be moved to the default project before deletion. When purge=false (soft delete/archive), the project and its databases/issues remain unchanged. |






<a name="bytebase-v1-GetProjectRequest"></a>

### GetProjectRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the project to retrieve. Format: projects/{project} |






<a name="bytebase-v1-Label"></a>

### Label
A label for categorizing and organizing issues.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| value | [string](#string) |  | The label value/name. |
| color | [google.type.Color](#google-type-Color) |  | The label color. |
| group | [string](#string) |  | The group this label belongs to. |






<a name="bytebase-v1-ListProjectsRequest"></a>

### ListProjectsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of projects to return. The service may return fewer than this value. If unspecified, at most 10 projects will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListProjects` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListProjects` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted projects if specified. |
| filter | [string](#string) |  | Filter the project. Check filter for SearchProjectsRequest for details. Supports filtering by name, resource_id, state, and labels (e.g., labels.environment == &#34;production&#34;). |
| order_by | [string](#string) |  | The order by of projects. Support title. The default sorting order is ascending. For example: - order_by = &#34;title&#34; - order_by = &#34;title desc&#34; - order_by = &#34;title asc&#34; |






<a name="bytebase-v1-ListProjectsResponse"></a>

### ListProjectsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| projects | [Project](#bytebase-v1-Project) | repeated | The projects from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-Project"></a>

### Project



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the project. Format: projects/{project} |
| state | [State](#bytebase-v1-State) |  | The lifecycle state of the project. |
| title | [string](#string) |  | The title or name of a project. It&#39;s not unique within the workspace. |
| webhooks | [Webhook](#bytebase-v1-Webhook) | repeated | The list of webhooks configured for the project. |
| data_classification_config_id | [string](#string) |  | The data classification configuration ID for the project. |
| issue_labels | [Label](#bytebase-v1-Label) | repeated | Labels available for tagging issues in this project. |
| force_issue_labels | [bool](#bool) |  | Force issue labels to be used when creating an issue. |
| enforce_issue_title | [bool](#bool) |  | Enforce issue title to be created by user instead of generated by Bytebase. |
| postgres_database_tenant_mode | [bool](#bool) |  | Whether to enable database tenant mode for PostgreSQL. If enabled, issues will include &#34;set role &lt;db_owner&gt;&#34; statement. |
| allow_self_approval | [bool](#bool) |  | Whether to allow issue creators to self-approve their own issues. |
| execution_retry_policy | [Project.ExecutionRetryPolicy](#bytebase-v1-Project-ExecutionRetryPolicy) |  | Execution retry policy for task runs. |
| ci_sampling_size | [int32](#int32) |  | The maximum number of databases to sample during CI data validation and SQL review. Without specification, sampling is disabled, resulting in full validation. |
| parallel_tasks_per_rollout | [int32](#int32) |  | The maximum number of parallel tasks allowed during rollout execution. |
| labels | [Project.LabelsEntry](#bytebase-v1-Project-LabelsEntry) | repeated | Labels are key-value pairs that can be attached to the project. For example, { &#34;environment&#34;: &#34;production&#34;, &#34;team&#34;: &#34;backend&#34; } |
| enforce_sql_review | [bool](#bool) |  | Whether to enforce SQL review checks to pass before issue creation. If enabled, issues cannot be created when SQL review finds errors. |
| require_issue_approval | [bool](#bool) |  | Whether to require issue approval before rollout. |
| require_plan_check_no_error | [bool](#bool) |  | Whether to require plan check to have no error before rollout. |
| allow_request_role | [bool](#bool) |  |  |
| allow_just_in_time_access | [bool](#bool) |  | Once enabled, users can request and use the just-in-time access in the SQL Editor. |
| allow_last_plan_editor_approval | [bool](#bool) |  | Whether to allow the last Plan editor to approve a database change issue. |
| export_setting | [Project.ExportSetting](#bytebase-v1-Project-ExportSetting) |  | Export configuration for this project. |






<a name="bytebase-v1-Project-ExecutionRetryPolicy"></a>

### Project.ExecutionRetryPolicy
Execution retry policy configuration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| maximum_retries | [int32](#int32) |  | The maximum number of retries for lock timeout errors. |






<a name="bytebase-v1-Project-ExportSetting"></a>

### Project.ExportSetting
Destinations offered for this project&#39;s exports, at most one per provider.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sharepoint | [SharePointDestination](#bytebase-v1-SharePointDestination) |  | Unset when the project has no SharePoint destination. |






<a name="bytebase-v1-Project-LabelsEntry"></a>

### Project.LabelsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="bytebase-v1-RemoveWebhookRequest"></a>

### RemoveWebhookRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| webhook | [Webhook](#bytebase-v1-Webhook) |  | The webhook to remove. Identified by its url. |






<a name="bytebase-v1-SearchProjectsRequest"></a>

### SearchProjectsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| show_deleted | [bool](#bool) |  | Show deleted projects if specified. |
| filter | [string](#string) |  | Filter the project. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - name: the project name, support &#34;==&#34; and &#34;.contains()&#34; operator. - resource_id: the project id, support &#34;==&#34;, &#34;in [xx]&#34; and &#34;.contains()&#34; operator. - exclude_default: if not include the default project, should be &#34;true&#34; or &#34;false&#34;, support &#34;==&#34; operator. - state: check the State enum for the values, support &#34;==&#34; operator. - labels.{key}: the project label, support &#34;==&#34; and &#34;in&#34; operators.

For example: name == &#34;project name&#34; name.contains(&#34;project name&#34;) resource_id == &#34;project id&#34; resource_id in [&#34;project id 1&#34;, &#34;project id 2&#34;] resource_id.contains(&#34;project id&#34;) exclude_default == true state == &#34;DELETED&#34; labels.environment == &#34;production&#34; labels.tier == &#34;critical&#34; labels.environment in [&#34;staging&#34;, &#34;prod&#34;] You can combine filter conditions like: name == &#34;project name&#34; &amp;&amp; resource_id.contains(&#34;project id&#34;) name.contains(&#34;project name&#34;) || resource_id == &#34;project id&#34; labels.environment == &#34;production&#34; &amp;&amp; labels.tier == &#34;critical&#34; |
| page_size | [int32](#int32) |  | The maximum number of projects to return. The service may return fewer than this value. If unspecified, at most 10 projects will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `SearchProjects` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `SearchProjects` must match the call that provided the page token. |
| order_by | [string](#string) |  | The order by of projects. Support title. The default sorting order is ascending. For example: - order_by = &#34;title&#34; - order_by = &#34;title desc&#34; - order_by = &#34;title asc&#34; |
| mcp_only | [bool](#bool) |  | Return only projects the workspace allows MCP to reach. The MCP mode does not change the result. |






<a name="bytebase-v1-SearchProjectsResponse"></a>

### SearchProjectsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| projects | [Project](#bytebase-v1-Project) | repeated | The projects from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-SharePointDestination"></a>

### SharePointDestination
A SharePoint document library root or folder that receives exports.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  | The URL of the library root or folder. Normalized to its canonical form and resolved with the workspace credentials on save. |






<a name="bytebase-v1-TestWebhookRequest"></a>

### TestWebhookRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project | [string](#string) |  | The name of the project which owns the webhook to test. Format: projects/{project} |
| webhook | [Webhook](#bytebase-v1-Webhook) |  | The webhook to test.

The url is what gets posted to. Reads do not return a saved webhook&#39;s url, so leave url empty and set name to test the one already stored; set url to test a url before saving it. |






<a name="bytebase-v1-TestWebhookResponse"></a>

### TestWebhookResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| error | [string](#string) |  | The result of the test, empty if the test is successful. It can quote the webhook&#39;s URL, which is a credential. |






<a name="bytebase-v1-UndeleteProjectRequest"></a>

### UndeleteProjectRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted project. Format: projects/{project} |






<a name="bytebase-v1-UpdateProjectRequest"></a>

### UpdateProjectRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| project | [Project](#bytebase-v1-Project) |  | The project to update.

The project&#39;s `name` field is used to identify the project to update. Format: projects/{project} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the project is not found, a new project will be created. In this situation, `update_mask` is ignored. |






<a name="bytebase-v1-UpdateWebhookRequest"></a>

### UpdateWebhookRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| webhook | [Webhook](#bytebase-v1-Webhook) |  | The webhook to modify. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the webhook is not found, a new webhook will be created. In this situation, `update_mask` is ignored. |






<a name="bytebase-v1-Webhook"></a>

### Webhook



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | name is the name of the webhook, generated by the server. format: projects/{project}/webhooks/{webhook} |
| type | [WebhookType](#bytebase-v1-WebhookType) |  | Webhook integration type. type is the type of the webhook. |
| title | [string](#string) |  | title is the title of the webhook. |
| url | [string](#string) |  | url is the url of the webhook, should be unique within the project.

Write-only: an incoming-webhook url is the whole credential for posting into the customer&#39;s chat, so reads leave it empty, the same way a data source&#39;s password and SSL material are left empty. Set it to change it.

Required to create a webhook. Not required on TestWebhook, where an empty url on a request that names a webhook means the one already stored, so the field carries no REQUIRED behavior it would contradict there. |
| url_supports_direct_message | [bool](#bool) |  | Whether the stored url&#39;s endpoint form can carry a direct message to the users an event mentions, rather than only a post to the channel the url names. False for a Microsoft Teams Power Automate workflow endpoint, which direct messages bypass entirely: a webhook with direct_message set sends them and returns, so the workflow post never happens.

Reads do not return the url, so a client editing a saved webhook cannot work this out for itself. It is a fact about the stored url and says nothing about what the url is. |
| direct_message | [bool](#bool) |  | if direct_message is set, the notification is sent directly to the persons and url will be ignored. IM integration setting should be set for this function to work. |
| notification_types | [Activity.Type](#bytebase-v1-Activity-Type) | repeated | notification_types is the list of activities types that the webhook is interested in. Bytebase will only send notifications to the webhook if the activity type is in the list. It should not be empty, and should be a subset of the following: - ISSUE_CREATED - ISSUE_APPROVAL_REQUESTED - ISSUE_SENT_BACK - ISSUE_APPROVED - PIPELINE_FAILED - PIPELINE_COMPLETED |





 


<a name="bytebase-v1-Activity-Type"></a>

### Activity.Type
Activity type enumeration.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified type. |
| ISSUE_CREATED | 10 | ISSUE_CREATED represents a new issue creation event. |
| ISSUE_APPROVAL_REQUESTED | 11 | ISSUE_APPROVAL_REQUESTED represents an approval request event. |
| ISSUE_SENT_BACK | 12 | ISSUE_SENT_BACK represents an issue being sent back by an approver. |
| PIPELINE_FAILED | 13 | PIPELINE_FAILED represents a pipeline failure event. |
| PIPELINE_COMPLETED | 14 | PIPELINE_COMPLETED represents a pipeline completion event. |
| ISSUE_APPROVED | 15 | ISSUE_APPROVED represents an issue being fully approved. |


 

 


<a name="bytebase-v1-ProjectService"></a>

### ProjectService
ProjectService manages projects that group databases and changes.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetProject | [GetProjectRequest](#bytebase-v1-GetProjectRequest) | [Project](#bytebase-v1-Project) | GetProject retrieves a project by name. Users with &#34;bb.projects.get&#34; permission on the workspace or the project owner can access this method. Permissions required: bb.projects.get |
| BatchGetProjects | [BatchGetProjectsRequest](#bytebase-v1-BatchGetProjectsRequest) | [BatchGetProjectsResponse](#bytebase-v1-BatchGetProjectsResponse) | BatchGetProjects retrieves multiple projects by their names. One resource per requested name, in request order. The first name that does not resolve fails the whole call (AIP-231: no partial response). Permissions required: bb.projects.get (on each named project) |
| ListProjects | [ListProjectsRequest](#bytebase-v1-ListProjectsRequest) | [ListProjectsResponse](#bytebase-v1-ListProjectsResponse) | Lists all projects in the workspace with optional filtering. Permissions required: bb.projects.list |
| SearchProjects | [SearchProjectsRequest](#bytebase-v1-SearchProjectsRequest) | [SearchProjectsResponse](#bytebase-v1-SearchProjectsResponse) | Searches for projects with advanced filtering capabilities. Permissions required: bb.projects.get (or project-level bb.projects.get for specific projects) |
| CreateProject | [CreateProjectRequest](#bytebase-v1-CreateProjectRequest) | [Project](#bytebase-v1-Project) | Creates a new project in the workspace. Permissions required: bb.projects.create |
| UpdateProject | [UpdateProjectRequest](#bytebase-v1-UpdateProjectRequest) | [Project](#bytebase-v1-Project) | Updates an existing project&#39;s properties. Permissions required: bb.projects.update |
| DeleteProject | [DeleteProjectRequest](#bytebase-v1-DeleteProjectRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes (soft-delete or purge) a project. Permissions required: bb.projects.delete |
| UndeleteProject | [UndeleteProjectRequest](#bytebase-v1-UndeleteProjectRequest) | [Project](#bytebase-v1-Project) | Restores a soft-deleted project. Permissions required: bb.projects.undelete |
| BatchDeleteProjects | [BatchDeleteProjectsRequest](#bytebase-v1-BatchDeleteProjectsRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes multiple projects in a single operation. Permissions required: bb.projects.delete |
| GetIamPolicy | [GetIamPolicyRequest](#bytebase-v1-GetIamPolicyRequest) | [IamPolicy](#bytebase-v1-IamPolicy) | Retrieves the IAM policy for a project. Permissions required: bb.projects.getIamPolicy |
| SetIamPolicy | [SetIamPolicyRequest](#bytebase-v1-SetIamPolicyRequest) | [IamPolicy](#bytebase-v1-IamPolicy) | Sets the IAM policy for a project. Permissions required: bb.projects.setIamPolicy |
| AddWebhook | [AddWebhookRequest](#bytebase-v1-AddWebhookRequest) | [Project](#bytebase-v1-Project) | Adds a webhook to a project for notifications. Permissions required: bb.projects.update |
| UpdateWebhook | [UpdateWebhookRequest](#bytebase-v1-UpdateWebhookRequest) | [Project](#bytebase-v1-Project) | Updates an existing webhook configuration. Permissions required: bb.projects.update |
| RemoveWebhook | [RemoveWebhookRequest](#bytebase-v1-RemoveWebhookRequest) | [Project](#bytebase-v1-Project) | Removes a webhook from a project. Permissions required: bb.projects.update |
| TestWebhook | [TestWebhookRequest](#bytebase-v1-TestWebhookRequest) | [TestWebhookResponse](#bytebase-v1-TestWebhookResponse) | Tests a webhook by sending a test notification. Permissions required: bb.projects.update |

 



<a name="v1_release_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/release_service.proto



<a name="bytebase-v1-CheckReleaseRequest"></a>

### CheckReleaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |
| release | [Release](#bytebase-v1-Release) |  | The release to check. |
| targets | [string](#string) | repeated | The targets to dry-run the release. Can be database or databaseGroup. Format: projects/{project}/databaseGroups/{databaseGroup} instances/{instance}/databases/{database} projects/{project}/instances/{instance}/databases/{database} |
| custom_rules | [string](#string) |  | Custom linting rules in natural language for AI-powered validation. Each rule should be a clear statement describing the desired schema constraint. Example: &#34;All tables must have a primary key&#34; Example: &#34;VARCHAR columns should specify a maximum length&#34; |
| vcs_user | [VCSUser](#bytebase-v1-VCSUser) |  | The non-bot VCS pull request or merge request creator observed by bytebase-release. If absent, Bytebase skips VCS user tracking and VCS user limit enforcement. |






<a name="bytebase-v1-CheckReleaseResponse"></a>

### CheckReleaseResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [CheckReleaseResponse.CheckResult](#bytebase-v1-CheckReleaseResponse-CheckResult) | repeated | The check results for each file and target combination. |
| affected_rows | [int64](#int64) |  | The total affected rows across all checks. |
| risk_level | [RiskLevel](#bytebase-v1-RiskLevel) |  | The aggregated risk level of the check. |






<a name="bytebase-v1-CheckReleaseResponse-CheckResult"></a>

### CheckReleaseResponse.CheckResult
Check result for a single release file on a target database.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| file | [string](#string) |  | The file path that is being checked. |
| target | [string](#string) |  | The target that the check is performed on. Should be a database. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| advices | [Advice](#bytebase-v1-Advice) | repeated | The list of advice for the file and the target. |
| affected_rows | [int64](#int64) |  | The count of affected rows of the statement on the target. |
| risk_level | [RiskLevel](#bytebase-v1-RiskLevel) |  | The risk level of the statement on the target. |






<a name="bytebase-v1-CreateReleaseRequest"></a>

### CreateReleaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |
| release | [Release](#bytebase-v1-Release) |  | The release to create. |
| release_id_template | [string](#string) |  | Template for release ID generation. Available variables: {date}, {time}, {timestamp}, {iteration}. Example: &#34;release_{date}-RC{iteration}&#34; generates &#34;release_20260119-RC00&#34;. Default: &#34;release_{date}-RC{iteration}&#34;. |
| release_id_timezone | [string](#string) |  | Timezone for {date} and {time} variables in the template. Must be a valid IANA timezone (e.g., &#34;UTC&#34;, &#34;America/Los_Angeles&#34;). Default: &#34;UTC&#34;. |






<a name="bytebase-v1-DeleteReleaseRequest"></a>

### DeleteReleaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the release to delete. Format: projects/{project}/releases/{release} |






<a name="bytebase-v1-GetReleaseRequest"></a>

### GetReleaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/releases/{release} |






<a name="bytebase-v1-ListReleaseCategoriesRequest"></a>

### ListReleaseCategoriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |






<a name="bytebase-v1-ListReleaseCategoriesResponse"></a>

### ListReleaseCategoriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| categories | [string](#string) | repeated | The unique category values in the project. |






<a name="bytebase-v1-ListReleasesRequest"></a>

### ListReleasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |
| page_size | [int32](#int32) |  | The maximum number of releases to return. The service may return fewer than this value. If unspecified, at most 10 releases will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListReleases` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListReleases` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted releases if specified. |
| filter | [string](#string) |  | Filter is used to filter releases returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - category: release category, support &#34;==&#34; operator.

For example: category == &#34;webapp&#34; |






<a name="bytebase-v1-ListReleasesResponse"></a>

### ListReleasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| releases | [Release](#bytebase-v1-Release) | repeated | The releases from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-Release"></a>

### Release



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/releases/{release} |
| category | [string](#string) |  | Category extracted from release name (e.g., &#34;webapp&#34;, &#34;analytics&#34;). Set by Bytebase action during release creation. |
| files | [Release.File](#bytebase-v1-Release-File) | repeated | The SQL files included in the release. |
| vcs_source | [Release.VCSSource](#bytebase-v1-Release-VCSSource) |  | The version control source of the release. |
| creator | [string](#string) |  | Format: users/hello@world.com |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| state | [State](#bytebase-v1-State) |  | The lifecycle state of the release. |
| type | [Release.Type](#bytebase-v1-Release-Type) |  | The type of schema change for all files in this release. |






<a name="bytebase-v1-Release-File"></a>

### Release.File
A SQL file in a release.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| path | [string](#string) |  | The path of the file. e.g., `2.2/V0001_create_table.sql`. |
| version | [string](#string) |  | The version identifier for the file. |
| sheet | [string](#string) |  | For inputs, we must either use `sheet` or `statement`. For outputs, we always use `sheet`. `statement` is the preview of the sheet content.

The sheet that holds the content. Format: projects/{project}/sheets/{sheet} |
| statement | [bytes](#bytes) |  | The raw SQL statement content. |
| sheet_sha256 | [string](#string) |  | The SHA256 hash value of the sheet content or the statement. |






<a name="bytebase-v1-Release-VCSSource"></a>

### Release.VCSSource
Version control system source information.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| vcs_type | [VCSType](#bytebase-v1-VCSType) |  | The type of VCS. |
| url | [string](#string) |  | The url link to the e.g., GitHub commit or pull request. |
| commit_sha | [string](#string) |  | The commit the release&#39;s files were read from. |
| branch | [string](#string) |  | The source branch. In a pull request build, the pull request&#39;s source branch rather than the platform&#39;s synthetic merge ref. Empty for a run on a tag or a merge queue&#39;s temporary branch. |
| commit_title | [string](#string) |  | The first line of the commit message. |
| author_name | [string](#string) |  | The author&#39;s display name: the commit&#39;s author where the CI platform exposes it, else the person who started the build. |
| author_login | [string](#string) |  | The author&#39;s login on the VCS platform: the commit&#39;s author, or the pull request&#39;s author in a pull request build. |
| pull_request | [Release.VCSSource.PullRequest](#bytebase-v1-Release-VCSSource-PullRequest) |  | The pull request the commit belongs to, when the build knows it. |






<a name="bytebase-v1-Release-VCSSource-PullRequest"></a>

### Release.VCSSource.PullRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  |  |
| number | [int64](#int64) |  |  |
| title | [string](#string) |  |  |






<a name="bytebase-v1-UndeleteReleaseRequest"></a>

### UndeleteReleaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted release. Format: projects/{project}/releases/{release} |






<a name="bytebase-v1-UpdateReleaseRequest"></a>

### UpdateReleaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| release | [Release](#bytebase-v1-Release) |  | The release to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to be updated. |






<a name="bytebase-v1-VCSUser"></a>

### VCSUser



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| vcs_type | [VCSType](#bytebase-v1-VCSType) |  |  |
| user_id | [string](#string) |  |  |
| user_name | [string](#string) |  |  |
| display_name | [string](#string) |  |  |





 


<a name="bytebase-v1-Release-Type"></a>

### Release.Type
The type of schema change.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified type. |
| VERSIONED | 1 | Versioned schema migration. |
| DECLARATIVE | 2 | Declarative schema definition. |


 

 


<a name="bytebase-v1-ReleaseService"></a>

### ReleaseService
ReleaseService manages releases for coordinating deployments.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetRelease | [GetReleaseRequest](#bytebase-v1-GetReleaseRequest) | [Release](#bytebase-v1-Release) | Retrieves a release by name. Permissions required: bb.releases.get |
| ListReleases | [ListReleasesRequest](#bytebase-v1-ListReleasesRequest) | [ListReleasesResponse](#bytebase-v1-ListReleasesResponse) | Lists releases in a project. Permissions required: bb.releases.list |
| CreateRelease | [CreateReleaseRequest](#bytebase-v1-CreateReleaseRequest) | [Release](#bytebase-v1-Release) | Creates a new release with SQL files. Permissions required: bb.releases.create |
| UpdateRelease | [UpdateReleaseRequest](#bytebase-v1-UpdateReleaseRequest) | [Release](#bytebase-v1-Release) | Updates an existing release. Permissions required: bb.releases.update When allow_missing=true, also requires: bb.releases.create |
| DeleteRelease | [DeleteReleaseRequest](#bytebase-v1-DeleteReleaseRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a release. Permissions required: bb.releases.delete |
| UndeleteRelease | [UndeleteReleaseRequest](#bytebase-v1-UndeleteReleaseRequest) | [Release](#bytebase-v1-Release) | Restores a deleted release. Permissions required: bb.releases.undelete |
| CheckRelease | [CheckReleaseRequest](#bytebase-v1-CheckReleaseRequest) | [CheckReleaseResponse](#bytebase-v1-CheckReleaseResponse) | Validates a release by dry-running checks on target databases. Permissions required: bb.releases.check |
| ListReleaseCategories | [ListReleaseCategoriesRequest](#bytebase-v1-ListReleaseCategoriesRequest) | [ListReleaseCategoriesResponse](#bytebase-v1-ListReleaseCategoriesResponse) | Lists all unique categories in a project. Permissions required: bb.releases.list |

 



<a name="v1_review_config_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/review_config_service.proto



<a name="bytebase-v1-CreateReviewConfigRequest"></a>

### CreateReviewConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| review_config | [ReviewConfig](#bytebase-v1-ReviewConfig) |  | The SQL review config to create. |






<a name="bytebase-v1-DeleteReviewConfigRequest"></a>

### DeleteReviewConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the SQL review config to delete. Format: reviewConfigs/{reviewConfig} |






<a name="bytebase-v1-GetReviewConfigRequest"></a>

### GetReviewConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the SQL review config to retrieve. Format: reviewConfigs/{reviewConfig} |






<a name="bytebase-v1-ListReviewConfigsRequest"></a>

### ListReviewConfigsRequest







<a name="bytebase-v1-ListReviewConfigsResponse"></a>

### ListReviewConfigsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| review_configs | [ReviewConfig](#bytebase-v1-ReviewConfig) | repeated | The SQL review configs from the specified request. |






<a name="bytebase-v1-ReviewConfig"></a>

### ReviewConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the SQL review config. Format: reviewConfigs/{reviewConfig} |
| title | [string](#string) |  | The title of the review configuration. |
| enabled | [bool](#bool) |  | Whether the review configuration is enabled. |
| rules | [SQLReviewRule](#bytebase-v1-SQLReviewRule) | repeated | The SQL review rules to enforce. |
| resources | [string](#string) | repeated | Resources using the config. Format: {resource}/{resource id}, e.g., environments/test. |






<a name="bytebase-v1-SQLReviewRule"></a>

### SQLReviewRule
SQL review rule configuration. Check the SQL_REVIEW_RULES_DOCUMENTATION.md for details.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [SQLReviewRule.Type](#bytebase-v1-SQLReviewRule-Type) |  | The type of SQL review rule. |
| level | [SQLReviewRule.Level](#bytebase-v1-SQLReviewRule-Level) |  | The severity level of the rule. |
| naming_payload | [SQLReviewRule.NamingRulePayload](#bytebase-v1-SQLReviewRule-NamingRulePayload) |  |  |
| number_payload | [SQLReviewRule.NumberRulePayload](#bytebase-v1-SQLReviewRule-NumberRulePayload) |  |  |
| string_array_payload | [SQLReviewRule.StringArrayRulePayload](#bytebase-v1-SQLReviewRule-StringArrayRulePayload) |  |  |
| comment_convention_payload | [SQLReviewRule.CommentConventionRulePayload](#bytebase-v1-SQLReviewRule-CommentConventionRulePayload) |  |  |
| string_payload | [SQLReviewRule.StringRulePayload](#bytebase-v1-SQLReviewRule-StringRulePayload) |  |  |
| naming_case_payload | [SQLReviewRule.NamingCaseRulePayload](#bytebase-v1-SQLReviewRule-NamingCaseRulePayload) |  |  |
| engine | [Engine](#bytebase-v1-Engine) |  | The database engine this rule applies to. |






<a name="bytebase-v1-SQLReviewRule-CommentConventionRulePayload"></a>

### SQLReviewRule.CommentConventionRulePayload



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| required | [bool](#bool) |  |  |
| max_length | [int32](#int32) |  |  |






<a name="bytebase-v1-SQLReviewRule-NamingCaseRulePayload"></a>

### SQLReviewRule.NamingCaseRulePayload



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| upper | [bool](#bool) |  |  |






<a name="bytebase-v1-SQLReviewRule-NamingRulePayload"></a>

### SQLReviewRule.NamingRulePayload
Payload message types for SQL review rules


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| max_length | [int32](#int32) |  |  |
| format | [string](#string) |  |  |






<a name="bytebase-v1-SQLReviewRule-NumberRulePayload"></a>

### SQLReviewRule.NumberRulePayload



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| number | [int32](#int32) |  |  |






<a name="bytebase-v1-SQLReviewRule-StringArrayRulePayload"></a>

### SQLReviewRule.StringArrayRulePayload



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| list | [string](#string) | repeated |  |






<a name="bytebase-v1-SQLReviewRule-StringRulePayload"></a>

### SQLReviewRule.StringRulePayload



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| value | [string](#string) |  |  |






<a name="bytebase-v1-UpdateReviewConfigRequest"></a>

### UpdateReviewConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| review_config | [ReviewConfig](#bytebase-v1-ReviewConfig) |  | The SQL review config to update.

The name field is used to identify the SQL review config to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the config is not found, a new config will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-SQLReviewRule-Level"></a>

### SQLReviewRule.Level
The severity level for SQL review rules.

| Name | Number | Description |
| ---- | ------ | ----------- |
| LEVEL_UNSPECIFIED | 0 | Unspecified level. |
| ERROR | 1 | Rule violation is an error. |
| WARNING | 2 | Rule violation is a warning. |



<a name="bytebase-v1-SQLReviewRule-Type"></a>

### SQLReviewRule.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| ENGINE_MYSQL_USE_INNODB | 1 |  |
| NAMING_FULLY_QUALIFIED | 2 |  |
| NAMING_TABLE | 3 |  |
| NAMING_COLUMN | 4 |  |
| NAMING_INDEX_PK | 5 |  |
| NAMING_INDEX_UK | 6 |  |
| NAMING_INDEX_FK | 7 |  |
| NAMING_INDEX_IDX | 8 |  |
| NAMING_COLUMN_AUTO_INCREMENT | 9 |  |
| NAMING_TABLE_NO_KEYWORD | 10 |  |
| NAMING_IDENTIFIER_NO_KEYWORD | 11 |  |
| NAMING_IDENTIFIER_CASE | 12 |  |
| STATEMENT_SELECT_NO_SELECT_ALL | 13 |  |
| STATEMENT_WHERE_REQUIRE_SELECT | 14 |  |
| STATEMENT_WHERE_REQUIRE_UPDATE_DELETE | 15 |  |
| STATEMENT_WHERE_NO_LEADING_WILDCARD_LIKE | 16 |  |
| STATEMENT_DISALLOW_ON_DEL_CASCADE | 17 |  |
| STATEMENT_DISALLOW_RM_TBL_CASCADE | 18 |  |
| STATEMENT_DISALLOW_COMMIT | 19 |  |
| STATEMENT_DISALLOW_LIMIT | 20 |  |
| STATEMENT_DISALLOW_ORDER_BY | 21 |  |
| STATEMENT_MERGE_ALTER_TABLE | 22 |  |
| STATEMENT_INSERT_ROW_LIMIT | 23 |  |
| STATEMENT_INSERT_MUST_SPECIFY_COLUMN | 24 |  |
| STATEMENT_INSERT_DISALLOW_ORDER_BY_RAND | 25 |  |
| STATEMENT_AFFECTED_ROW_LIMIT | 26 |  |
| STATEMENT_DML_DRY_RUN | 27 |  |
| STATEMENT_DISALLOW_ADD_COLUMN_WITH_DEFAULT | 28 |  |
| STATEMENT_ADD_CHECK_NOT_VALID | 29 |  |
| STATEMENT_ADD_FOREIGN_KEY_NOT_VALID | 30 |  |
| STATEMENT_DISALLOW_ADD_NOT_NULL | 31 |  |
| STATEMENT_CREATE_SPECIFY_SCHEMA | 33 |  |
| STATEMENT_CHECK_SET_ROLE_VARIABLE | 34 |  |
| STATEMENT_WHERE_NO_EQUAL_NULL | 37 |  |
| STATEMENT_WHERE_DISALLOW_FUNCTIONS_AND_CALCULATIONS | 38 |  |
| STATEMENT_WHERE_MAXIMUM_LOGICAL_OPERATOR_COUNT | 40 |  |
| STATEMENT_MAXIMUM_STATEMENTS_IN_TRANSACTION | 43 |  |
| STATEMENT_NON_TRANSACTIONAL | 45 |  |
| STATEMENT_ADD_COLUMN_WITHOUT_POSITION | 46 |  |
| STATEMENT_DISALLOW_OFFLINE_DDL | 47 |  |
| STATEMENT_DISALLOW_CROSS_DB_QUERIES | 48 |  |
| STATEMENT_MAX_EXECUTION_TIME | 49 |  |
| STATEMENT_REQUIRE_ALGORITHM_OPTION | 50 |  |
| STATEMENT_REQUIRE_LOCK_OPTION | 51 |  |
| STATEMENT_OBJECT_OWNER_CHECK | 52 |  |
| TABLE_REQUIRE_PK | 53 |  |
| TABLE_NO_FOREIGN_KEY | 54 |  |
| TABLE_DROP_NAMING_CONVENTION | 55 |  |
| TABLE_COMMENT | 56 |  |
| TABLE_DISALLOW_PARTITION | 57 |  |
| TABLE_DISALLOW_TRIGGER | 58 |  |
| TABLE_NO_DUPLICATE_INDEX | 59 |  |
| TABLE_TEXT_FIELDS_TOTAL_LENGTH | 60 |  |
| TABLE_DISALLOW_SET_CHARSET | 61 |  |
| TABLE_DISALLOW_DDL | 62 |  |
| TABLE_DISALLOW_DML | 63 |  |
| TABLE_LIMIT_SIZE | 64 |  |
| TABLE_REQUIRE_CHARSET | 65 |  |
| TABLE_REQUIRE_COLLATION | 66 |  |
| COLUMN_REQUIRED | 67 |  |
| COLUMN_NO_NULL | 68 |  |
| COLUMN_DISALLOW_CHANGE_TYPE | 69 |  |
| COLUMN_SET_DEFAULT_FOR_NOT_NULL | 70 |  |
| COLUMN_DISALLOW_CHANGE | 71 |  |
| COLUMN_DISALLOW_CHANGING_ORDER | 72 |  |
| COLUMN_DISALLOW_DROP | 73 |  |
| COLUMN_DISALLOW_DROP_IN_INDEX | 74 |  |
| COLUMN_COMMENT | 75 |  |
| COLUMN_AUTO_INCREMENT_MUST_INTEGER | 76 |  |
| COLUMN_TYPE_DISALLOW_LIST | 77 |  |
| COLUMN_DISALLOW_SET_CHARSET | 78 |  |
| COLUMN_MAXIMUM_CHARACTER_LENGTH | 79 |  |
| COLUMN_MAXIMUM_VARCHAR_LENGTH | 80 |  |
| COLUMN_AUTO_INCREMENT_INITIAL_VALUE | 81 |  |
| COLUMN_AUTO_INCREMENT_MUST_UNSIGNED | 82 |  |
| COLUMN_CURRENT_TIME_COUNT_LIMIT | 83 |  |
| COLUMN_REQUIRE_DEFAULT | 84 |  |
| COLUMN_DEFAULT_DISALLOW_VOLATILE | 85 |  |
| COLUMN_ADD_NOT_NULL_REQUIRE_DEFAULT | 86 |  |
| COLUMN_REQUIRE_CHARSET | 87 |  |
| COLUMN_REQUIRE_COLLATION | 88 |  |
| SCHEMA_BACKWARD_COMPATIBILITY | 89 |  |
| DATABASE_DROP_EMPTY_DATABASE | 90 |  |
| INDEX_NO_DUPLICATE_COLUMN | 91 |  |
| INDEX_KEY_NUMBER_LIMIT | 92 |  |
| INDEX_PK_TYPE_LIMIT | 93 |  |
| INDEX_TYPE_NO_BLOB | 94 |  |
| INDEX_TOTAL_NUMBER_LIMIT | 95 |  |
| INDEX_PRIMARY_KEY_TYPE_ALLOWLIST | 96 |  |
| INDEX_CREATE_CONCURRENTLY | 97 |  |
| INDEX_TYPE_ALLOW_LIST | 98 |  |
| INDEX_NOT_REDUNDANT | 99 |  |
| SYSTEM_CHARSET_ALLOWLIST | 100 |  |
| SYSTEM_COLLATION_ALLOWLIST | 101 |  |
| SYSTEM_COMMENT_LENGTH | 102 |  |
| SYSTEM_PROCEDURE_DISALLOW_CREATE | 103 |  |
| SYSTEM_EVENT_DISALLOW_CREATE | 104 |  |
| SYSTEM_VIEW_DISALLOW_CREATE | 105 |  |
| SYSTEM_FUNCTION_DISALLOW_CREATE | 106 |  |
| SYSTEM_FUNCTION_DISALLOWED_LIST | 107 |  |
| ADVICE_ONLINE_MIGRATION | 108 |  |
| BUILTIN_PRIOR_BACKUP_CHECK | 109 |  |
| BUILTIN_WALK_THROUGH_CHECK | 110 |  |
| STATEMENT_DISALLOW_TRUNCATE | 111 |  |
| BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE | 112 |  |


 

 


<a name="bytebase-v1-ReviewConfigService"></a>

### ReviewConfigService
ReviewConfigService manages approval flow configurations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateReviewConfig | [CreateReviewConfigRequest](#bytebase-v1-CreateReviewConfigRequest) | [ReviewConfig](#bytebase-v1-ReviewConfig) | Creates a new SQL review configuration. Permissions required: bb.reviewConfigs.create |
| ListReviewConfigs | [ListReviewConfigsRequest](#bytebase-v1-ListReviewConfigsRequest) | [ListReviewConfigsResponse](#bytebase-v1-ListReviewConfigsResponse) | Lists all SQL review configurations. Permissions required: bb.reviewConfigs.list |
| GetReviewConfig | [GetReviewConfigRequest](#bytebase-v1-GetReviewConfigRequest) | [ReviewConfig](#bytebase-v1-ReviewConfig) | Retrieves a SQL review configuration by name. Permissions required: bb.reviewConfigs.get |
| UpdateReviewConfig | [UpdateReviewConfigRequest](#bytebase-v1-UpdateReviewConfigRequest) | [ReviewConfig](#bytebase-v1-ReviewConfig) | Updates a SQL review configuration. Permissions required: bb.reviewConfigs.update When allow_missing=true, also requires: bb.reviewConfigs.create |
| DeleteReviewConfig | [DeleteReviewConfigRequest](#bytebase-v1-DeleteReviewConfigRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a SQL review configuration. Permissions required: bb.reviewConfigs.delete |

 



<a name="v1_revision_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/revision_service.proto



<a name="bytebase-v1-BatchCreateRevisionsRequest"></a>

### BatchCreateRevisionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource shared by all revisions being created. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| requests | [CreateRevisionRequest](#bytebase-v1-CreateRevisionRequest) | repeated | The request message specifying the revisions to create. A maximum of 100 revisions can be created in a batch. |






<a name="bytebase-v1-BatchCreateRevisionsResponse"></a>

### BatchCreateRevisionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| revisions | [Revision](#bytebase-v1-Revision) | repeated | The created revisions. |






<a name="bytebase-v1-CreateRevisionRequest"></a>

### CreateRevisionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| revision | [Revision](#bytebase-v1-Revision) |  | The revision to create. |






<a name="bytebase-v1-DeleteRevisionRequest"></a>

### DeleteRevisionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the revision to delete. Format: instances/{instance}/databases/{database}/revisions/{revision} or projects/{project}/instances/{instance}/databases/{database}/revisions/{revision} |






<a name="bytebase-v1-GetRevisionRequest"></a>

### GetRevisionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the revision. Format: instances/{instance}/databases/{database}/revisions/{revision} or projects/{project}/instances/{instance}/databases/{database}/revisions/{revision} |






<a name="bytebase-v1-ListRevisionsRequest"></a>

### ListRevisionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent of the revisions. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| page_size | [int32](#int32) |  | The maximum number of revisions to return. The service may return fewer than this value. If unspecified, at most 10 revisions will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListRevisions` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListRevisions` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Whether to include deleted revisions in the results. |






<a name="bytebase-v1-ListRevisionsResponse"></a>

### ListRevisionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| revisions | [Revision](#bytebase-v1-Revision) | repeated | The revisions from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-Revision"></a>

### Revision



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: instances/{instance}/databases/{database}/revisions/{revision} or projects/{project}/instances/{instance}/databases/{database}/revisions/{revision} |
| release | [string](#string) |  | Format: projects/{project}/releases/{release} Can be empty. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| deleter | [string](#string) |  | Format: users/hello@world.com Can be empty. |
| delete_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Can be empty. |
| file | [string](#string) |  | Format: projects/{project}/releases/{release}/files/{file_path} The file_path segment is URL-encoded since file paths may contain &#34;/&#34;. Can be empty. |
| version | [string](#string) |  | The schema version string for this revision. |
| sheet | [string](#string) |  | The sheet that holds the content. Format: projects/{project}/sheets/{sheet} |
| sheet_sha256 | [string](#string) |  | The SHA256 hash value of the sheet. |
| task_run | [string](#string) |  | The task run associated with the revision. Can be empty. Format: projects/{project}/plans/{plan}/rollout/stages/{stage}/tasks/{task}/taskRuns/{taskRun} |
| type | [Revision.Type](#bytebase-v1-Revision-Type) |  | The type of the revision. |





 


<a name="bytebase-v1-Revision-Type"></a>

### Revision.Type
The type of schema revision.

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 | Unspecified type. |
| VERSIONED | 1 | Versioned schema migration. |
| DECLARATIVE | 2 | Declarative schema definition. |


 

 


<a name="bytebase-v1-RevisionService"></a>

### RevisionService
RevisionService manages schema revision history.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListRevisions | [ListRevisionsRequest](#bytebase-v1-ListRevisionsRequest) | [ListRevisionsResponse](#bytebase-v1-ListRevisionsResponse) | Lists schema revisions for a database. Permissions required: bb.revisions.list |
| GetRevision | [GetRevisionRequest](#bytebase-v1-GetRevisionRequest) | [Revision](#bytebase-v1-Revision) | Retrieves a schema revision by name. Permissions required: bb.revisions.get |
| BatchCreateRevisions | [BatchCreateRevisionsRequest](#bytebase-v1-BatchCreateRevisionsRequest) | [BatchCreateRevisionsResponse](#bytebase-v1-BatchCreateRevisionsResponse) | Creates multiple schema revisions in a single operation. Permissions required: bb.revisions.create |
| DeleteRevision | [DeleteRevisionRequest](#bytebase-v1-DeleteRevisionRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a schema revision. Permissions required: bb.revisions.delete |

 



<a name="v1_role_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/role_service.proto



<a name="bytebase-v1-CreateRoleRequest"></a>

### CreateRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [Role](#bytebase-v1-Role) |  | The role to create. |
| role_id | [string](#string) |  | The ID to use for the role, which will become the final component of the role&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z][A-Z][0-9]/. |






<a name="bytebase-v1-DeleteRoleRequest"></a>

### DeleteRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the role to delete. Format: roles/{role} |






<a name="bytebase-v1-GetRoleRequest"></a>

### GetRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the role to retrieve. Format: roles/{role} |






<a name="bytebase-v1-ListRolesRequest"></a>

### ListRolesRequest







<a name="bytebase-v1-ListRolesResponse"></a>

### ListRolesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| roles | [Role](#bytebase-v1-Role) | repeated | The roles from the specified request. |






<a name="bytebase-v1-Role"></a>

### Role
Role defines a set of permissions that can be assigned to users.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Resource name. Format: roles/{role} |
| title | [string](#string) |  | Human-readable title. |
| description | [string](#string) |  | Optional description of the role. |
| permissions | [string](#string) | repeated | List of permission identifiers granted by this role. |
| type | [Role.Type](#bytebase-v1-Role-Type) |  | Role type indicating if it&#39;s built-in or custom. |






<a name="bytebase-v1-UpdateRoleRequest"></a>

### UpdateRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [Role](#bytebase-v1-Role) |  | The role to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| allow_missing | [bool](#bool) |  | If set to true, and the role is not found, a new role will be created. In this situation, `update_mask` is ignored. |





 


<a name="bytebase-v1-Role-Type"></a>

### Role.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| BUILT_IN | 1 | System-defined role that cannot be modified. |
| CUSTOM | 2 | User-defined role that can be modified. |


 

 


<a name="bytebase-v1-RoleService"></a>

### RoleService
RoleService manages workspace roles and permissions.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListRoles | [ListRolesRequest](#bytebase-v1-ListRolesRequest) | [ListRolesResponse](#bytebase-v1-ListRolesResponse) | Lists roles in the workspace. Permissions required: bb.roles.list |
| GetRole | [GetRoleRequest](#bytebase-v1-GetRoleRequest) | [Role](#bytebase-v1-Role) | Retrieves a role by name. Permissions required: bb.roles.get |
| CreateRole | [CreateRoleRequest](#bytebase-v1-CreateRoleRequest) | [Role](#bytebase-v1-Role) | Creates a new custom role. Permissions required: bb.roles.create |
| UpdateRole | [UpdateRoleRequest](#bytebase-v1-UpdateRoleRequest) | [Role](#bytebase-v1-Role) | Updates a role&#39;s properties. Permissions required: bb.roles.update When allow_missing=true, also requires: bb.roles.create |
| DeleteRole | [DeleteRoleRequest](#bytebase-v1-DeleteRoleRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a custom role. Permissions required: bb.roles.delete |

 



<a name="v1_saved_query_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/saved_query_service.proto



<a name="bytebase-v1-CreateSavedQueryRequest"></a>

### CreateSavedQueryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The project to create the saved query in. Format: projects/{project} |
| saved_query | [SavedQuery](#bytebase-v1-SavedQuery) |  | The saved query to create. |






<a name="bytebase-v1-DeleteSavedQueryRequest"></a>

### DeleteSavedQueryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/savedQueries/{savedQuery} |






<a name="bytebase-v1-GetSavedQueryPolicyRequest"></a>

### GetSavedQueryPolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resource | [string](#string) |  | Format: projects/{project}/savedQueries/{savedQuery} |






<a name="bytebase-v1-GetSavedQueryRequest"></a>

### GetSavedQueryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/savedQueries/{savedQuery} |






<a name="bytebase-v1-ListSavedQueriesRequest"></a>

### ListSavedQueriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The project to list saved queries in, or &#34;projects/-&#34; for every project. Format: projects/{project} |
| filter | [string](#string) |  | Filter the result, in CEL. See https://github.com/google/cel-spec

Supported fields: - creator: the creator in &#34;users/{email}&#34; format. Supports &#34;==&#34; and &#34;!=&#34;.

For example: creator == &#34;users/alice@example.com&#34; |
| page_size | [int32](#int32) |  | The maximum number of saved queries to return. The service may return fewer. Defaults to 10; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token from a previous ListSavedQueries call. Keep every other parameter the same as the call that returned it. |
| order_by | [string](#string) |  | Sort the results, per https://google.aip.dev/132#ordering. Supported fields: `update_time`, `create_time`, `title`; append &#34; desc&#34; for descending, e.g. &#34;update_time desc&#34; for most recently modified first. A modification is a title, content, database, or folder write; sharing and stars do not count, and a never-modified saved query counts its create time. Empty means `title` ascending. `resource_id` is always appended as a final tiebreak so pages stay stable. |






<a name="bytebase-v1-ListSavedQueriesResponse"></a>

### ListSavedQueriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| saved_queries | [SavedQuery](#bytebase-v1-SavedQuery) | repeated |  |
| next_page_token | [string](#string) |  | Pass to the next ListSavedQueries call to fetch the following page. Empty on the last page. |






<a name="bytebase-v1-MoveMySavedQueriesRequest"></a>

### MoveMySavedQueriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |
| source_folder | [string](#string) |  | The folder to move, descendants included, e.g. &#34;a/b&#34;. |
| target_folder | [string](#string) |  | Where it lands. A path like &#34;a/b/c&#34;; empty drops the `source_folder` prefix, promoting the folder&#39;s contents toward the root. |






<a name="bytebase-v1-MoveMySavedQueriesResponse"></a>

### MoveMySavedQueriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| moved_count | [int32](#int32) |  | How many moved. |






<a name="bytebase-v1-SavedQuery"></a>

### SavedQuery



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Server-generated. Format: projects/{project}/savedQueries/{savedQuery} |
| project | [string](#string) |  | Format: projects/{project} |
| database | [string](#string) |  | The connected database, which must belong to the saved query&#39;s own project. Empty when none is connected, or when the database no longer exists. Format: instances/{instance}/databases/{database} or projects/{project}/instances/{instance}/databases/{database} |
| title | [string](#string) |  | The title of the saved query. |
| creator | [string](#string) |  | The owner. Ownership does not transfer. Format: users/{email} |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| content | [bytes](#bytes) |  | The SQL text. SearchSavedQueries returns a truncated preview; GetSavedQuery returns the full text. |
| content_size | [int64](#int64) |  | The full size of the content, which may exceed the `content` returned. |
| starred | [bool](#bool) |  | Whether the calling user starred it. |
| folder | [string](#string) |  | The folder holding this saved query. A path like &#34;a/b/c&#34;; empty means unfiled. |






<a name="bytebase-v1-SavedQueryBinding"></a>

### SavedQueryBinding
Binds members to one access level on one saved query.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| level | [SavedQueryBinding.Level](#bytebase-v1-SavedQueryBinding-Level) |  |  |
| members | [string](#string) | repeated | The members granted `level`: &#34;user:{email}&#34; or &#34;group:{email}&#34; only.

Service accounts cannot be grantees — they reach their own saved queries as the creator. Naming one under &#34;user:&#34; grants nothing rather than failing. Groups are stored as references, so membership stays live. |






<a name="bytebase-v1-SavedQueryPolicy"></a>

### SavedQueryPolicy
Who a saved query is shared with, and at what level. No bindings means
private. The creator is never a binding member; ownership cannot be granted.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bindings | [SavedQueryBinding](#bytebase-v1-SavedQueryBinding) | repeated | At most one binding per level. A member listed under two levels is rejected rather than resolved to the higher one. |
| etag | [string](#string) |  | The etag of the policy as read. SetSavedQueryPolicy requires it and fails with ABORTED when it no longer matches. |






<a name="bytebase-v1-SearchSavedQueriesRequest"></a>

### SearchSavedQueriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |
| filter | [string](#string) |  | Filter the result, in CEL. See https://github.com/google/cel-spec

Supported fields: - name: the saved query name. Supports &#34;==&#34; and &#34;in [...]&#34;. - title: the title. Supports &#34;contains&#34;. - creator: the creator in &#34;users/{email}&#34; format. Supports &#34;==&#34; and &#34;!=&#34;. - shared: whether a binding shares the saved query with the caller. Their own saved queries, and ones visible only through a project-level bb.savedQueries.get, are not &#34;shared&#34;. Supports &#34;==&#34;. - starred: whether the caller starred it. Supports &#34;==&#34;. - folder: the exact folder path. Supports &#34;==&#34;.

Use `creator == &#34;users/{me}&#34;` for a My view and `shared == true` for a Shared view. Prefer `shared` over `creator !=`: with a project-level bb.savedQueries.get, `creator !=` also matches saved queries nobody shared with the caller.

For example: creator == &#34;users/alice@example.com&#34; shared == true starred == true title.contains(&#34;weekly report&#34;) folder == &#34;foo/bar&#34; |
| page_size | [int32](#int32) |  | The maximum number of saved queries to return. The service may return fewer. Defaults to 10; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token from a previous SearchSavedQueries call. Keep every other parameter the same as the call that returned it. |






<a name="bytebase-v1-SearchSavedQueriesResponse"></a>

### SearchSavedQueriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| saved_queries | [SavedQuery](#bytebase-v1-SavedQuery) | repeated |  |
| next_page_token | [string](#string) |  | Pass to the next SearchSavedQueries call to fetch the following page. Empty on the last page. |






<a name="bytebase-v1-SearchSavedQueryFoldersRequest"></a>

### SearchSavedQueryFoldersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: projects/{project} |
| filter | [string](#string) |  | Filter folders by the saved queries they hold. Takes the same fields and syntax as SearchSavedQueries.filter, except `title`. A folder is returned when at least one saved query the caller can read matches. |






<a name="bytebase-v1-SearchSavedQueryFoldersResponse"></a>

### SearchSavedQueryFoldersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| folders | [string](#string) | repeated | Folder paths, every ancestor prefix included, sorted. A folder is a path on saved queries (&#34;a/b/c&#34;), so empty folders cannot exist. |






<a name="bytebase-v1-SetSavedQueryPolicyRequest"></a>

### SetSavedQueryPolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resource | [string](#string) |  | Format: projects/{project}/savedQueries/{savedQuery} |
| policy | [SavedQueryPolicy](#bytebase-v1-SavedQueryPolicy) |  | The new policy, replacing the stored one in full. Empty `bindings` makes the saved query private again. |






<a name="bytebase-v1-UpdateSavedQueryRequest"></a>

### UpdateSavedQueryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| saved_query | [SavedQuery](#bytebase-v1-SavedQuery) |  | `saved_query.name` identifies the saved query to update. Format: projects/{project}/savedQueries/{savedQuery} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | Fields to update, relative to the saved query (`title`, not `saved_query.title`). Supported: `title`, `content`, `database`, `folder`. At least one path is required. |






<a name="bytebase-v1-UpdateSavedQueryStarRequest"></a>

### UpdateSavedQueryStarRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: projects/{project}/savedQueries/{savedQuery} |
| starred | [bool](#bool) |  | Whether the caller stars the saved query. |





 


<a name="bytebase-v1-SavedQueryBinding-Level"></a>

### SavedQueryBinding.Level
Nested to avoid colliding with the package-scoped EDITOR in
DatabaseChangeMode.

| Name | Number | Description |
| ---- | ------ | ----------- |
| LEVEL_UNSPECIFIED | 0 |  |
| VIEWER | 1 | Holds bb.savedQueries.get and bb.savedQueries.getIamPolicy on the saved query: open and read it, and see who it is shared with. |
| EDITOR | 2 | VIEWER, plus bb.savedQueries.update: write the title, content, database, and folder. Not deletion, not setIamPolicy. |


 

 


<a name="bytebase-v1-SavedQueryService"></a>

### SavedQueryService
SavedQueryService manages saved queries in the SQL Editor.

A saved query is private to its creator until shared. Permissions come from
three places:
- The creator owns the saved query and holds every permission on it.
- A VIEWER binding grants bb.savedQueries.get and getIamPolicy; an EDITOR
  binding adds update.
- Permissions granted on the project or workspace apply to every saved
  query in the project, private ones included.
A caller without a method&#39;s permission gets NotFound, not
PermissionDenied, so private names stay unprobeable. Running a saved query
is governed by the SQL Editor&#39;s database permissions, not by this service.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateSavedQuery | [CreateSavedQueryRequest](#bytebase-v1-CreateSavedQueryRequest) | [SavedQuery](#bytebase-v1-SavedQuery) | Create a saved query. The creator becomes the owner and the saved query starts private. Permissions required: bb.savedQueries.create on the project |
| GetSavedQuery | [GetSavedQueryRequest](#bytebase-v1-GetSavedQueryRequest) | [SavedQuery](#bytebase-v1-SavedQuery) | Get a saved query with its full content. Permissions required: bb.savedQueries.get (creator, VIEWER/EDITOR binding, or project-level grant) |
| ListSavedQueries | [ListSavedQueriesRequest](#bytebase-v1-ListSavedQueriesRequest) | [ListSavedQueriesResponse](#bytebase-v1-ListSavedQueriesResponse) | List saved queries for auditing. The permission alone grants reading every matched saved query with full content, private ones included; bindings are ignored. Use parent &#34;projects/-&#34; for all projects. Results default to title ascending; see `order_by`. Permissions required: bb.savedQueries.list on the project, or on the workspace when the parent is &#34;projects/-&#34; |
| SearchSavedQueries | [SearchSavedQueriesRequest](#bytebase-v1-SearchSavedQueriesRequest) | [SearchSavedQueriesResponse](#bytebase-v1-SearchSavedQueriesResponse) | Search saved queries in one project. Returns content previews of the saved queries the caller can read, the same access rule as GetSavedQuery. Permissions required: bb.savedQueries.search on the project |
| SearchSavedQueryFolders | [SearchSavedQueryFoldersRequest](#bytebase-v1-SearchSavedQueryFoldersRequest) | [SearchSavedQueryFoldersResponse](#bytebase-v1-SearchSavedQueryFoldersResponse) | Search folder paths. A path is returned when it holds at least one saved query the caller can read, the same access rule as SearchSavedQueries. Permissions required: bb.savedQueries.search on the project |
| UpdateSavedQuery | [UpdateSavedQueryRequest](#bytebase-v1-UpdateSavedQueryRequest) | [SavedQuery](#bytebase-v1-SavedQuery) | Update a saved query. `database` must belong to the saved query&#39;s project. Permissions required: bb.savedQueries.update (creator, EDITOR binding, or project-level grant) |
| UpdateSavedQueryStar | [UpdateSavedQueryStarRequest](#bytebase-v1-UpdateSavedQueryStarRequest) | [SavedQuery](#bytebase-v1-SavedQuery) | Star or unstar a saved query for the caller. Stars are personal: nobody else sees them and they grant nothing. The caller can star any saved query they can read. When access is lost the star is hidden, not deleted; it comes back if access returns. Permissions required: bb.savedQueries.get (creator, VIEWER/EDITOR binding, or project-level grant) |
| MoveMySavedQueries | [MoveMySavedQueriesRequest](#bytebase-v1-MoveMySavedQueriesRequest) | [MoveMySavedQueriesResponse](#bytebase-v1-MoveMySavedQueriesResponse) | Move the caller&#39;s saved queries filed under `source_folder`, descendants included, into `target_folder`: renaming &#34;a/b&#34; to &#34;a/c&#34; also moves &#34;a/b/deep&#34;. Only the caller&#39;s own saved queries move; the response counts how many did. Re-filing a single saved query is UpdateSavedQuery&#39;s `folder` field. Permissions required: creator |
| DeleteSavedQuery | [DeleteSavedQueryRequest](#bytebase-v1-DeleteSavedQueryRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a saved query and every user&#39;s stars on it. An EDITOR binding cannot delete. Permissions required: bb.savedQueries.delete (creator or project-level grant) |
| GetSavedQueryPolicy | [GetSavedQueryPolicyRequest](#bytebase-v1-GetSavedQueryPolicyRequest) | [SavedQueryPolicy](#bytebase-v1-SavedQueryPolicy) | Get a saved query&#39;s sharing policy: who it is shared with, at what level. Permissions required: bb.savedQueries.getIamPolicy (creator, VIEWER/EDITOR binding, or project-level grant) |
| SetSavedQueryPolicy | [SetSavedQueryPolicyRequest](#bytebase-v1-SetSavedQueryPolicyRequest) | [SavedQueryPolicy](#bytebase-v1-SavedQueryPolicy) | Replace a saved query&#39;s sharing policy in full. `policy.etag` must match the stored policy; a mismatch fails with ABORTED. Permissions required: bb.savedQueries.setIamPolicy (creator or project-level grant; no predefined role carries it) |

 



<a name="v1_service_account_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/service_account_service.proto



<a name="bytebase-v1-CreateServiceAccountRequest"></a>

### CreateServiceAccountRequest
Request message for creating a service account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource where this service account will be created. Format: projects/{project} for project-level, workspaces/{id} for workspace-level. |
| service_account_id | [string](#string) |  | The ID to use for the service account, which will become the final component of the service account&#39;s email in the format: {service_account_id}@service.bytebase.com or {service_account_id}@{project-id}.service.bytebase.com |
| service_account | [ServiceAccount](#bytebase-v1-ServiceAccount) |  | The service account to create. |






<a name="bytebase-v1-DeleteServiceAccountRequest"></a>

### DeleteServiceAccountRequest
Request message for deleting a service account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the service account to delete. Format: serviceAccounts/{email} |






<a name="bytebase-v1-GetServiceAccountRequest"></a>

### GetServiceAccountRequest
Request message for getting a service account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the service account to retrieve. Format: serviceAccounts/{email} |






<a name="bytebase-v1-ListServiceAccountsRequest"></a>

### ListServiceAccountsRequest
Request message for listing service accounts.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource. Format: projects/{project} for project-level, workspaces/{id} for workspace-level. |
| page_size | [int32](#int32) |  | The maximum number of service accounts to return. The service may return fewer than this value. If unspecified, at most 10 service accounts will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListServiceAccounts` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListServiceAccounts` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted service accounts if specified. |
| filter | [string](#string) |  | Filter is used to filter service accounts returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - name: the service account name, support &#34;==&#34; and &#34;.contains()&#34; operator. - email: the service account email, support &#34;==&#34;, &#34;in [xx]&#34; and &#34;.contains()&#34; operator. - state: check State enum for values, support &#34;==&#34; operator.

For example: name == &#34;ed&#34; name.contains(&#34;ed&#34;) state == &#34;DELETED&#34; email == &#34;ed@service.bytebase.com&#34; email in [&#34;ed@service.bytebase.com&#34;] email.contains(&#34;ed&#34;) |






<a name="bytebase-v1-ListServiceAccountsResponse"></a>

### ListServiceAccountsResponse
Response message for listing service accounts.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| service_accounts | [ServiceAccount](#bytebase-v1-ServiceAccount) | repeated | The service accounts from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-ServiceAccount"></a>

### ServiceAccount
ServiceAccount represents an API integration account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the service account. Format: serviceAccounts/{email} |
| state | [State](#bytebase-v1-State) |  | The state of the service account. |
| email | [string](#string) |  | The email of the service account. For workspace-level: {name}@service.bytebase.com For project-level: {name}@{project-id}.service.bytebase.com |
| title | [string](#string) |  | The display title of the service account. |
| service_key | [string](#string) |  | The service key for authentication. Only returned on creation or key rotation. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The timestamp when the service account was created. |






<a name="bytebase-v1-UndeleteServiceAccountRequest"></a>

### UndeleteServiceAccountRequest
Request message for restoring a deleted service account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted service account. Format: serviceAccounts/{email} |






<a name="bytebase-v1-UpdateServiceAccountRequest"></a>

### UpdateServiceAccountRequest
Request message for updating a service account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| service_account | [ServiceAccount](#bytebase-v1-ServiceAccount) |  | The service account to update.

The service account&#39;s `name` field is used to identify the service account to update. Format: serviceAccounts/{email} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. Supported fields: title, service_key (triggers key rotation) |





 

 

 


<a name="bytebase-v1-ServiceAccountService"></a>

### ServiceAccountService
ServiceAccountService manages service accounts for API integrations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateServiceAccount | [CreateServiceAccountRequest](#bytebase-v1-CreateServiceAccountRequest) | [ServiceAccount](#bytebase-v1-ServiceAccount) | Creates a new service account. For workspace-level: parent is workspaces/{id}, permission bb.serviceAccounts.create on workspace. For project-level: parent is projects/{project}, permission bb.serviceAccounts.create on project. |
| GetServiceAccount | [GetServiceAccountRequest](#bytebase-v1-GetServiceAccountRequest) | [ServiceAccount](#bytebase-v1-ServiceAccount) | Gets a service account by name. Permissions required: bb.serviceAccounts.get |
| ListServiceAccounts | [ListServiceAccountsRequest](#bytebase-v1-ListServiceAccountsRequest) | [ListServiceAccountsResponse](#bytebase-v1-ListServiceAccountsResponse) | Lists service accounts. For workspace-level: parent is workspaces/{id}, permission bb.serviceAccounts.list on workspace. For project-level: parent is projects/{project}, permission bb.serviceAccounts.list on project. |
| UpdateServiceAccount | [UpdateServiceAccountRequest](#bytebase-v1-UpdateServiceAccountRequest) | [ServiceAccount](#bytebase-v1-ServiceAccount) | Updates a service account. Permissions required: bb.serviceAccounts.update |
| DeleteServiceAccount | [DeleteServiceAccountRequest](#bytebase-v1-DeleteServiceAccountRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a service account. Permissions required: bb.serviceAccounts.delete |
| UndeleteServiceAccount | [UndeleteServiceAccountRequest](#bytebase-v1-UndeleteServiceAccountRequest) | [ServiceAccount](#bytebase-v1-ServiceAccount) | Restores a deleted service account. Permissions required: bb.serviceAccounts.undelete |

 



<a name="v1_sheet_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/sheet_service.proto



<a name="bytebase-v1-BatchCreateSheetsRequest"></a>

### BatchCreateSheetsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource where all sheets will be created. Format: projects/{project} |
| requests | [CreateSheetRequest](#bytebase-v1-CreateSheetRequest) | repeated |  |






<a name="bytebase-v1-BatchCreateSheetsResponse"></a>

### BatchCreateSheetsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sheets | [Sheet](#bytebase-v1-Sheet) | repeated |  |






<a name="bytebase-v1-CreateSheetRequest"></a>

### CreateSheetRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource where this sheet will be created. Format: projects/{project} |
| sheet | [Sheet](#bytebase-v1-Sheet) |  | The sheet to create. |






<a name="bytebase-v1-GetSheetRequest"></a>

### GetSheetRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the sheet to retrieve. Format: projects/{project}/sheets/{sheet} |
| raw | [bool](#bool) |  | By default, the content of the sheet is cut off, set the `raw` to true to retrieve the full content. |






<a name="bytebase-v1-Sheet"></a>

### Sheet



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the sheet resource. Format: projects/{project}/sheets/{sheet} The sheet ID is generated by the server on creation and cannot be changed. |
| content | [bytes](#bytes) |  | The content of the sheet. By default, it will be cut off, if it doesn&#39;t match the `content_size`, you can set the `raw` to true in GetSheet request to retrieve the full content. |
| content_size | [int64](#int64) |  | content_size is the full size of the content, may not match the size of the `content` field. |





 

 

 


<a name="bytebase-v1-SheetService"></a>

### SheetService
SheetService manages SQL scripts and saved queries.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateSheet | [CreateSheetRequest](#bytebase-v1-CreateSheetRequest) | [Sheet](#bytebase-v1-Sheet) | Creates a new SQL sheet. Permissions required: bb.sheets.create |
| BatchCreateSheets | [BatchCreateSheetsRequest](#bytebase-v1-BatchCreateSheetsRequest) | [BatchCreateSheetsResponse](#bytebase-v1-BatchCreateSheetsResponse) | Creates multiple SQL sheets in a single operation. Permissions required: bb.sheets.create |
| GetSheet | [GetSheetRequest](#bytebase-v1-GetSheetRequest) | [Sheet](#bytebase-v1-Sheet) | Retrieves a SQL sheet by name. Permissions required: bb.sheets.get |

 



<a name="v1_subscription_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/subscription_service.proto



<a name="bytebase-v1-CancelPurchaseRequest"></a>

### CancelPurchaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| feedback | [string](#string) |  | Reason the customer is canceling. Maps to Stripe&#39;s cancellation_details.feedback. Valid Stripe values: &#34;customer_service&#34;, &#34;low_quality&#34;, &#34;missing_features&#34;, &#34;switched_service&#34;, &#34;too_complex&#34;, &#34;too_expensive&#34;, &#34;unused&#34;, &#34;other&#34;. Required. |
| comment | [string](#string) |  | Optional free-form comment. Max 500 chars (Stripe limit). |
| etag | [string](#string) |  | Required for CLOUD. Cancel only the subscription the caller reviewed. |






<a name="bytebase-v1-CreatePurchaseRequest"></a>

### CreatePurchaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plan | [PlanType](#bytebase-v1-PlanType) |  |  |
| interval | [BillingInterval](#bytebase-v1-BillingInterval) |  |  |
| seats | [int32](#int32) |  | Total seats, including the plan&#39;s free allowance. CLOUD bills only the excess. |






<a name="bytebase-v1-ExportVCSProviderUsersRequest"></a>

### ExportVCSProviderUsersRequest







<a name="bytebase-v1-ExportVCSProviderUsersResponse"></a>

### ExportVCSProviderUsersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |






<a name="bytebase-v1-FeatureGroup"></a>

### FeatureGroup
A set of features that a plan can include by name.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| features | [PlanFeature](#bytebase-v1-PlanFeature) | repeated |  |






<a name="bytebase-v1-FeatureRequirement"></a>

### FeatureRequirement
A display hint, not an access check. Plans need not inherit each other&#39;s features.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| feature | [PlanFeature](#bytebase-v1-PlanFeature) |  |  |
| minimum_plan | [PlanType](#bytebase-v1-PlanType) |  | First eligible upgrade target that includes this feature. |






<a name="bytebase-v1-GetPaymentInfoRequest"></a>

### GetPaymentInfoRequest







<a name="bytebase-v1-GetSubscriptionRequest"></a>

### GetSubscriptionRequest







<a name="bytebase-v1-ListPurchasePlansRequest"></a>

### ListPurchasePlansRequest







<a name="bytebase-v1-ListPurchasePlansResponse"></a>

### ListPurchasePlansResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plans | [PurchasePlan](#bytebase-v1-PurchasePlan) | repeated |  |






<a name="bytebase-v1-PaymentInfo"></a>

### PaymentInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| total_price | [string](#string) |  | Total amount paid for the current billing period, in the smallest currency unit (e.g. cents). |
| currency | [string](#string) |  |  |
| period_start | [string](#string) |  |  |
| period_end | [string](#string) |  |  |
| invoice_url | [string](#string) |  | Stripe Billing Portal URL for invoice management. |
| cancel_at_period_end | [bool](#bool) |  | Whether the subscription is scheduled to cancel at the end of the current billing period. |
| next_period_price | [string](#string) |  | Amount that will be charged at the next renewal, in the smallest currency unit (e.g. cents). Empty when the subscription will not renew (e.g. scheduled to cancel at period end). |
| status | [PaymentInfo.Status](#bytebase-v1-PaymentInfo-Status) |  |  |
| seats | [int32](#int32) |  | Effective and requested total seats, including the free allowance. Zero pending seats means there is no outstanding change. |
| pending_seats | [int32](#int32) |  |  |
| etag | [string](#string) |  | Pass this revision to UpdatePurchase or CancelPurchase. |
| effective_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When a scheduled reduction or cancellation will take effect. |
| renewal_pending | [bool](#bool) |  | The last confirmed Cloud term ended and renewal is not yet confirmed. Seats can remain active during grace, but the term no longer accepts edits. |






<a name="bytebase-v1-PlanConfig"></a>

### PlanConfig
Shared catalog loaded from plan.yaml. These are configuration inputs, not
the resolved entitlements returned for an individual workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plans | [PlanLimitConfig](#bytebase-v1-PlanLimitConfig) | repeated | Declaration order controls the order of purchase offers only. |
| feature_groups | [PlanConfig.FeatureGroupsEntry](#bytebase-v1-PlanConfig-FeatureGroupsEntry) | repeated | Reusable feature sets keyed by the names referenced in PlanLimitConfig.groups. |






<a name="bytebase-v1-PlanConfig-FeatureGroupsEntry"></a>

### PlanConfig.FeatureGroupsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [FeatureGroup](#bytebase-v1-FeatureGroup) |  |  |






<a name="bytebase-v1-PlanLimitConfig"></a>

### PlanLimitConfig
Defaults for one plan before license overrides.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [PlanType](#bytebase-v1-PlanType) |  |  |
| maximum_instance_count | [int32](#int32) |  | Default registration limit: a positive instance count or -1 for unlimited. |
| maximum_seat_count | [int32](#int32) |  | Seat limit: a positive seat count or -1 for unlimited. On CLOUD this caps the purchasable total; the base allowance is offer.free_seat_count. |
| features | [PlanFeature](#bytebase-v1-PlanFeature) | repeated | Additional grants specific to this plan, such as a support entitlement. |
| groups | [string](#string) | repeated | Named groups to include. Each feature must occur only once across all referenced groups and the plan-specific features. |
| audit_log_retention_days | [int32](#int32) |  | Audit log visibility in days. Zero means no access, -1 means unlimited. |
| offer | [PlanOffer](#bytebase-v1-PlanOffer) |  | Omit to exclude the plan from the purchase catalog. An empty offer lists the plan without enabling self-service purchase. |
| upgrade_targets | [PlanType](#bytebase-v1-PlanType) | repeated | Eligible feature upgrades in preference order, independent of checkout. |
| scheduled_instance_sync | [bool](#bool) |  | Whether Bytebase syncs instances on a schedule. |






<a name="bytebase-v1-PlanOffer"></a>

### PlanOffer
Purchase terms, independent of the features and limits a workspace receives.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| self_service_purchase | [bool](#bool) |  | Whether the plan can be purchased directly through checkout. |
| free_seat_count | [int32](#int32) |  | Seats deducted from the purchased quantity when calculating the price. This does not increase the workspace&#39;s seat limit. |
| price_per_seat_per_month | [int32](#int32) |  | Monthly price per billable seat in USD cents, even for annual billing. |
| intervals | [BillingInterval](#bytebase-v1-BillingInterval) | repeated | Billing intervals offered at checkout. Self-service plans require at least one. |






<a name="bytebase-v1-PurchaseBillingMethod"></a>

### PurchaseBillingMethod



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| interval | [BillingInterval](#bytebase-v1-BillingInterval) |  |  |
| discount | [PurchaseDiscount](#bytebase-v1-PurchaseDiscount) |  |  |






<a name="bytebase-v1-PurchaseDiscount"></a>

### PurchaseDiscount



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [PurchaseDiscount.Type](#bytebase-v1-PurchaseDiscount-Type) |  |  |
| value | [int32](#int32) |  |  |






<a name="bytebase-v1-PurchasePlan"></a>

### PurchasePlan



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [PlanType](#bytebase-v1-PlanType) |  |  |
| self_service_purchase | [bool](#bool) |  |  |
| additionals | [PurchasePlanAdditional](#bytebase-v1-PurchasePlanAdditional) | repeated |  |
| billing_methods | [PurchaseBillingMethod](#bytebase-v1-PurchaseBillingMethod) | repeated |  |






<a name="bytebase-v1-PurchasePlanAdditional"></a>

### PurchasePlanAdditional



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [PurchasePlanAdditional.Type](#bytebase-v1-PurchasePlanAdditional-Type) |  |  |
| unit_price | [int32](#int32) |  | Price in USD cents per month. |
| free_count | [int32](#int32) |  |  |
| minimum_count | [int32](#int32) |  |  |
| maximum_count | [int32](#int32) |  | -1 means unlimited. |






<a name="bytebase-v1-PurchaseResponse"></a>

### PurchaseResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_url | [string](#string) |  | If set, redirect to this Stripe Checkout URL. An empty URL does not confirm payment. Refresh the subscription to see effective capacity and GetPaymentInfo for any pending change. |
| session_id | [string](#string) |  | Stripe Checkout Session ID. Used to verify the session after redirect. |






<a name="bytebase-v1-Subscription"></a>

### Subscription
A workspace&#39;s subscription. Use entitlements for feature checks and limits
rather than inferring them from the plan or the license claims below.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plan | [PlanType](#bytebase-v1-PlanType) |  | Effective plan after license validation and deployment-specific fallback. |
| seats | [int32](#int32) |  | Effective total seats on CLOUD, otherwise the licensed seat limit. Zero or negative values use the plan default. |
| instances | [int32](#int32) |  | Instance registration limit from the license. Only positive values override the plan default. |
| active_instances | [int32](#int32) |  | Licensed instance count written in the license. It limits nothing: the console shows it until a license that sold it separately is renewed. |
| expires_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | License expiration, retained on fallback to FREE. For Stripe-managed subscriptions, use GetPaymentInfo for the billing period instead. |
| trialing | [bool](#bool) |  |  |
| org_name | [string](#string) |  |  |
| ha | [bool](#bool) |  | Whether high availability (multiple replicas) is enabled. |
| entitlements | [SubscriptionEntitlements](#bytebase-v1-SubscriptionEntitlements) |  | Plan defaults with license overrides applied. Older servers may omit this field. A present but empty policy grants no features. |






<a name="bytebase-v1-SubscriptionEntitlements"></a>

### SubscriptionEntitlements
Product access for this workspace. It does not grant the caller IAM permissions.
Each maximum is a capacity, not current usage; -1 means unlimited.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| features | [PlanFeature](#bytebase-v1-PlanFeature) | repeated | Features included in the subscription, for every registered instance. |
| maximum_seat_count | [int32](#int32) |  | Maximum number of seat-occupying users in the workspace. |
| maximum_instance_count | [int32](#int32) |  | Maximum number of instances the workspace can register. |
| audit_log_retention_days | [int32](#int32) |  | How far back audit logs are visible: 0 for no access, -1 for all history. |
| requirements | [FeatureRequirement](#bytebase-v1-FeatureRequirement) | repeated | Suggested upgrades for features missing from this workspace. A missing entry means there is no upgrade to suggest, not that access was granted. |
| scheduled_instance_sync | [bool](#bool) |  | Whether Bytebase syncs instances on a schedule. |






<a name="bytebase-v1-UpdatePurchaseRequest"></a>

### UpdatePurchaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plan | [PlanType](#bytebase-v1-PlanType) |  |  |
| interval | [BillingInterval](#bytebase-v1-BillingInterval) |  |  |
| seats | [int32](#int32) |  | New total seat count, not a delta. Cancel to return to the included allowance. |
| etag | [string](#string) |  |  |






<a name="bytebase-v1-UploadLicenseRequest"></a>

### UploadLicenseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| license | [string](#string) |  |  |






<a name="bytebase-v1-VerifyCheckoutSessionRequest"></a>

### VerifyCheckoutSessionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| session_id | [string](#string) |  | The same Stripe Checkout Session ID PurchaseResponse mints, arriving back the other way, so it carries the same classification. VerifyCheckoutSession is EXCLUDED, and a refusal of it streams its request to the stdout audit log, so leaving this unannotated would write the id into that line while the response that produced it was redacted. |






<a name="bytebase-v1-VerifyCheckoutSessionResponse"></a>

### VerifyCheckoutSessionResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [string](#string) |  | Stripe Checkout Session status: &#34;complete&#34;, &#34;expired&#34;, or &#34;open&#34;. |





 


<a name="bytebase-v1-BillingInterval"></a>

### BillingInterval


| Name | Number | Description |
| ---- | ------ | ----------- |
| BILLING_INTERVAL_UNSPECIFIED | 0 |  |
| MONTH | 1 |  |
| YEAR | 2 |  |



<a name="bytebase-v1-PaymentInfo-Status"></a>

### PaymentInfo.Status
Cloud billing details are available to subscription managers only.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATUS_UNSPECIFIED | 0 |  |
| CHECKOUT_PENDING | 1 |  |
| ACTIVE | 2 |  |
| PAUSED | 3 |  |
| CANCELED | 4 |  |



<a name="bytebase-v1-PlanFeature"></a>

### PlanFeature
PlanFeature represents the available features in Bytebase

| Name | Number | Description |
| ---- | ------ | ----------- |
| FEATURE_UNSPECIFIED | 0 |  |
| FEATURE_DATABASE_CHANGE | 1 | Database Change Management |
| FEATURE_GIT_BASED_SCHEMA_VERSION_CONTROL | 2 |  |
| FEATURE_DECLARATIVE_SCHEMA_MIGRATION | 3 |  |
| FEATURE_COMPARE_AND_SYNC_SCHEMA | 4 |  |
| FEATURE_ONLINE_SCHEMA_CHANGE | 5 |  |
| FEATURE_PRE_DEPLOYMENT_SQL_REVIEW | 6 |  |
| FEATURE_AUTOMATIC_BACKUP_BEFORE_DATA_CHANGES | 7 |  |
| FEATURE_ONE_CLICK_DATA_ROLLBACK | 8 |  |
| FEATURE_MULTI_DATABASE_BATCH_CHANGES | 9 |  |
| FEATURE_PROGRESSIVE_ENVIRONMENT_DEPLOYMENT | 10 |  |
| FEATURE_SCHEDULED_ROLLOUT_TIME | 11 |  |
| FEATURE_DATABASE_CHANGELOG | 12 |  |
| FEATURE_SCHEMA_DRIFT_DETECTION | 13 |  |
| FEATURE_ROLLOUT_POLICY | 14 |  |
| FEATURE_WEB_BASED_SQL_EDITOR | 15 | SQL Editor &amp; Development |
| FEATURE_SQL_EDITOR_ADMIN_MODE | 16 |  |
| FEATURE_NATURAL_LANGUAGE_TO_SQL | 17 |  |
| FEATURE_AI_QUERY_EXPLANATION | 18 |  |
| FEATURE_AI_QUERY_SUGGESTIONS | 19 |  |
| FEATURE_AUTO_COMPLETE | 20 |  |
| FEATURE_SCHEMA_DIAGRAM | 21 |  |
| FEATURE_SCHEMA_EDITOR | 22 |  |
| FEATURE_DATA_EXPORT | 23 |  |
| FEATURE_DATA_OFFLINE_EXPORT | 24 |  |
| FEATURE_QUERY_HISTORY | 25 |  |
| FEATURE_SAVED_AND_SHARED_SQL_SCRIPTS | 26 |  |
| FEATURE_BATCH_QUERY | 27 |  |
| FEATURE_INSTANCE_READ_ONLY_CONNECTION | 28 |  |
| FEATURE_QUERY_POLICY | 29 |  |
| FEATURE_RESTRICT_COPYING_DATA | 30 |  |
| FEATURE_IAM | 31 | Security &amp; Compliance |
| FEATURE_INSTANCE_SSL_CONNECTION | 32 |  |
| FEATURE_INSTANCE_CONNECTION_OVER_SSH_TUNNEL | 33 |  |
| FEATURE_INSTANCE_CONNECTION_IAM_AUTHENTICATION | 34 |  |
| FEATURE_GOOGLE_AND_GITHUB_SSO | 35 |  |
| FEATURE_USER_GROUPS | 36 |  |
| FEATURE_DISALLOW_SELF_SERVICE_SIGNUP | 37 |  |
| FEATURE_CUSTOM_INSTANCE_SYNC_TIME | 38 |  |
| FEATURE_CUSTOM_INSTANCE_CONNECTION_LIMIT | 39 |  |
| FEATURE_RISK_ASSESSMENT | 40 |  |
| FEATURE_APPROVAL_WORKFLOW | 41 |  |
| FEATURE_AUDIT_LOG | 42 |  |
| FEATURE_ENTERPRISE_SSO | 43 |  |
| FEATURE_TWO_FA | 44 |  |
| FEATURE_PASSWORD_RESTRICTIONS | 45 |  |
| FEATURE_DISALLOW_PASSWORD_SIGNIN | 46 |  |
| FEATURE_CUSTOM_ROLES | 47 |  |
| FEATURE_REQUEST_ROLE_WORKFLOW | 48 |  |
| FEATURE_JIT | 49 |  |
| FEATURE_DATA_MASKING | 50 |  |
| FEATURE_DATA_CLASSIFICATION | 51 |  |
| FEATURE_SCIM | 52 |  |
| FEATURE_DIRECTORY_SYNC | 53 |  |
| FEATURE_TOKEN_DURATION_CONTROL | 54 |  |
| FEATURE_EXTERNAL_SECRET_MANAGER | 55 |  |
| FEATURE_USER_EMAIL_DOMAIN_RESTRICTION | 56 |  |
| FEATURE_PROJECT_MANAGEMENT | 57 | Administration &amp; Support |
| FEATURE_ENVIRONMENT_MANAGEMENT | 58 |  |
| FEATURE_IM_NOTIFICATIONS | 59 |  |
| FEATURE_TERRAFORM_PROVIDER | 60 |  |
| FEATURE_DATABASE_GROUPS | 61 |  |
| FEATURE_ENVIRONMENT_TIERS | 62 |  |
| FEATURE_DASHBOARD_ANNOUNCEMENT | 63 |  |
| FEATURE_API_INTEGRATION_GUIDANCE | 64 |  |
| FEATURE_CUSTOM_LOGO | 65 |  |
| FEATURE_WATERMARK | 66 |  |
| FEATURE_ROADMAP_PRIORITIZATION | 67 |  |
| FEATURE_CUSTOM_MSA | 68 |  |
| FEATURE_COMMUNITY_SUPPORT | 69 |  |
| FEATURE_EMAIL_SUPPORT | 70 |  |
| FEATURE_DEDICATED_SUPPORT_WITH_SLA | 71 |  |
| FEATURE_SHAREPOINT_EXPORT | 72 | Upload exports to SharePoint. |
| FEATURE_AI_SQL_REVIEW | 73 | Unused: the AI SQL review needs no license. |



<a name="bytebase-v1-PlanType"></a>

### PlanType
Identifies a subscription plan. Enum values do not define a feature hierarchy.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PLAN_TYPE_UNSPECIFIED | 0 | Unspecified plan type. |
| FREE | 1 | Free plan with basic features and no cost. |
| TEAM | 2 | Existing signed Team licenses only. Not available for purchase. |
| ENTERPRISE | 3 | Enterprise plan with advanced features and dedicated support. |
| CLOUD | 4 | Cloud seat purchases change capacity only. This plan has no feature upgrades and is not a valid self-hosted license. |



<a name="bytebase-v1-PurchaseDiscount-Type"></a>

### PurchaseDiscount.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| PERCENTAGE_OFF | 1 |  |
| FIXED_MONTH_OFF | 2 |  |
| FIXED_PRICE_OFF | 3 |  |



<a name="bytebase-v1-PurchasePlanAdditional-Type"></a>

### PurchasePlanAdditional.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| USER | 1 |  |


 

 


<a name="bytebase-v1-SubscriptionService"></a>

### SubscriptionService
SubscriptionService manages enterprise subscriptions and licensing.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetSubscription | [GetSubscriptionRequest](#bytebase-v1-GetSubscriptionRequest) | [Subscription](#bytebase-v1-Subscription) | Returns the workspace policy. Without an active license, self-hosted workspaces use FREE and Cloud workspaces use the included CLOUD allowance. |
| ExportVCSProviderUsers | [ExportVCSProviderUsersRequest](#bytebase-v1-ExportVCSProviderUsersRequest) | [ExportVCSProviderUsersResponse](#bytebase-v1-ExportVCSProviderUsersResponse) | Exports active VCS users as CSV. |
| UploadLicense | [UploadLicenseRequest](#bytebase-v1-UploadLicenseRequest) | [Subscription](#bytebase-v1-Subscription) | Uploads an enterprise license (self-hosted only). |
| CreatePurchase | [CreatePurchaseRequest](#bytebase-v1-CreatePurchaseRequest) | [PurchaseResponse](#bytebase-v1-PurchaseResponse) | CreatePurchase creates a new subscription purchase (SaaS only). Returns a Stripe Checkout URL for the user to complete payment. |
| UpdatePurchase | [UpdatePurchaseRequest](#bytebase-v1-UpdatePurchaseRequest) | [PurchaseResponse](#bytebase-v1-PurchaseResponse) | UpdatePurchase updates an existing subscription (SaaS only). May return a Stripe Checkout URL if payment method change is needed. |
| CancelPurchase | [CancelPurchaseRequest](#bytebase-v1-CancelPurchaseRequest) | [PurchaseResponse](#bytebase-v1-PurchaseResponse) | CancelPurchase cancels an active subscription (SaaS only). |
| GetPaymentInfo | [GetPaymentInfoRequest](#bytebase-v1-GetPaymentInfoRequest) | [PaymentInfo](#bytebase-v1-PaymentInfo) | GetPaymentInfo returns payment details for the current subscription (SaaS only). |
| VerifyCheckoutSession | [VerifyCheckoutSessionRequest](#bytebase-v1-VerifyCheckoutSessionRequest) | [VerifyCheckoutSessionResponse](#bytebase-v1-VerifyCheckoutSessionResponse) | VerifyCheckoutSession verifies a Stripe Checkout Session status (SaaS only). |
| ListPurchasePlans | [ListPurchasePlansRequest](#bytebase-v1-ListPurchasePlansRequest) | [ListPurchasePlansResponse](#bytebase-v1-ListPurchasePlansResponse) | ListPurchasePlans returns available plans for self-service purchase. |

 



<a name="v1_workload_identity_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/workload_identity_service.proto



<a name="bytebase-v1-CreateWorkloadIdentityRequest"></a>

### CreateWorkloadIdentityRequest
Request message for creating a workload identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource where this workload identity will be created. Format: projects/{project} for project-level, workspaces/{id} for workspace-level. |
| workload_identity_id | [string](#string) |  | The ID to use for the workload identity, which will become the final component of the workload identity&#39;s email in the format: {workload_identity_id}@workload.bytebase.com or {workload_identity_id}@{project-id}.workload.bytebase.com |
| workload_identity | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) |  | The workload identity to create. |






<a name="bytebase-v1-DeleteWorkloadIdentityRequest"></a>

### DeleteWorkloadIdentityRequest
Request message for deleting a workload identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the workload identity to delete. Format: workloadIdentities/{email} |






<a name="bytebase-v1-GetWorkloadIdentityRequest"></a>

### GetWorkloadIdentityRequest
Request message for getting a workload identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the workload identity to retrieve. Format: workloadIdentities/{email} |






<a name="bytebase-v1-ListWorkloadIdentitiesRequest"></a>

### ListWorkloadIdentitiesRequest
Request message for listing workload identities.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The parent resource. Format: projects/{project} for project-level, workspaces/{id} for workspace-level. |
| page_size | [int32](#int32) |  | The maximum number of workload identities to return. The service may return fewer than this value. If unspecified, at most 10 workload identities will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListWorkloadIdentities` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListWorkloadIdentities` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted workload identities if specified. |
| filter | [string](#string) |  | Filter is used to filter workload identities returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - name: the workload identity name, support &#34;==&#34; and &#34;.contains()&#34; operator. - email: the workload identity email, support &#34;==&#34;, &#34;in [xx]&#34; and &#34;.contains()&#34; operator. - state: check State enum for values, support &#34;==&#34; operator.

For example: name == &#34;ed&#34; name.contains(&#34;ed&#34;) state == &#34;DELETED&#34; email == &#34;ed@workload.bytebase.com&#34; email in [&#34;ed@workload.bytebase.com&#34;] email.contains(&#34;ed&#34;) |






<a name="bytebase-v1-ListWorkloadIdentitiesResponse"></a>

### ListWorkloadIdentitiesResponse
Response message for listing workload identities.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workload_identities | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) | repeated | The workload identities from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="bytebase-v1-UndeleteWorkloadIdentityRequest"></a>

### UndeleteWorkloadIdentityRequest
Request message for restoring a deleted workload identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted workload identity. Format: workloadIdentities/{email} |






<a name="bytebase-v1-UpdateWorkloadIdentityRequest"></a>

### UpdateWorkloadIdentityRequest
Request message for updating a workload identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workload_identity | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) |  | The workload identity to update.

The workload identity&#39;s `name` field is used to identify the workload identity to update. Format: workloadIdentities/{email} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. Supported fields: title, workload_identity_config |






<a name="bytebase-v1-WorkloadIdentity"></a>

### WorkloadIdentity
WorkloadIdentity represents an external CI/CD workload identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the workload identity. Format: workloadIdentities/{email} |
| state | [State](#bytebase-v1-State) |  | The state of the workload identity. |
| email | [string](#string) |  | The email of the workload identity. For workspace-level: {name}@workload.bytebase.com For project-level: {name}@{project-id}.workload.bytebase.com |
| title | [string](#string) |  | The display title of the workload identity. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The timestamp when the workload identity was created. |
| workload_identity_config | [WorkloadIdentityConfig](#bytebase-v1-WorkloadIdentityConfig) |  | The workload identity configuration for OIDC token validation. |






<a name="bytebase-v1-WorkloadIdentityConfig"></a>

### WorkloadIdentityConfig
WorkloadIdentityConfig for API layer


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| provider_type | [WorkloadIdentityConfig.ProviderType](#bytebase-v1-WorkloadIdentityConfig-ProviderType) |  | Provider configuration mode. |
| issuer_url | [string](#string) |  | HTTPS URL of the OIDC issuer. The exchange fetches {issuer_url}/.well-known/openid-configuration to verify a token, unless jwks_url names the key set directly. |
| allowed_audiences | [string](#string) | repeated | Audiences a token may be minted for. A token authenticates if its `aud` claim matches any entry. |
| subject_pattern | [string](#string) |  | The subject a token must carry, e.g. &#34;repo:owner/repo:ref:refs/heads/main&#34;. A trailing &#34;*&#34; is a prefix match. For GitHub and GitLab subjects it must complete an owner or group segment, so &#34;repo:my-org/*&#34; is accepted and &#34;repo:*&#34; is not. Other issuers write other vocabularies, so a wildcard outside those two is accepted as given. |
| jwks_url | [string](#string) |  | Optional JWKS endpoint. When empty, use OIDC discovery from issuer_url. |





 


<a name="bytebase-v1-WorkloadIdentityConfig-ProviderType"></a>

### WorkloadIdentityConfig.ProviderType
ProviderType identifies the workload identity configuration mode.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PROVIDER_TYPE_UNSPECIFIED | 0 |  |
| GITHUB | 1 |  |
| GITLAB | 2 |  |
| OIDC | 3 |  |


 

 


<a name="bytebase-v1-WorkloadIdentityService"></a>

### WorkloadIdentityService
WorkloadIdentityService manages workload identities for external CI/CD integrations.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateWorkloadIdentity | [CreateWorkloadIdentityRequest](#bytebase-v1-CreateWorkloadIdentityRequest) | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) | Creates a new workload identity. For workspace-level: parent is workspaces/{id}, permission bb.workloadIdentities.create on workspace. For project-level: parent is projects/{project}, permission bb.workloadIdentities.create on project. |
| GetWorkloadIdentity | [GetWorkloadIdentityRequest](#bytebase-v1-GetWorkloadIdentityRequest) | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) | Gets a workload identity by name. Permissions required: bb.workloadIdentities.get |
| ListWorkloadIdentities | [ListWorkloadIdentitiesRequest](#bytebase-v1-ListWorkloadIdentitiesRequest) | [ListWorkloadIdentitiesResponse](#bytebase-v1-ListWorkloadIdentitiesResponse) | Lists workload identities. For workspace-level: parent is workspaces/{id}, permission bb.workloadIdentities.list on workspace. For project-level: parent is projects/{project}, permission bb.workloadIdentities.list on project. |
| UpdateWorkloadIdentity | [UpdateWorkloadIdentityRequest](#bytebase-v1-UpdateWorkloadIdentityRequest) | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) | Updates a workload identity. Permissions required: bb.workloadIdentities.update |
| DeleteWorkloadIdentity | [DeleteWorkloadIdentityRequest](#bytebase-v1-DeleteWorkloadIdentityRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Deletes a workload identity. Permissions required: bb.workloadIdentities.delete |
| UndeleteWorkloadIdentity | [UndeleteWorkloadIdentityRequest](#bytebase-v1-UndeleteWorkloadIdentityRequest) | [WorkloadIdentity](#bytebase-v1-WorkloadIdentity) | Restores a deleted workload identity. Permissions required: bb.workloadIdentities.undelete |

 



<a name="v1_workspace_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/workspace_service.proto



<a name="bytebase-v1-DeleteWorkspaceRequest"></a>

### DeleteWorkspaceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace} |






<a name="bytebase-v1-GetWorkspaceRequest"></a>

### GetWorkspaceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The workspace name, format: workspaces/{workspace}. Use &#34;workspaces/-&#34; to get the current/default workspace. |






<a name="bytebase-v1-LeaveWorkspaceRequest"></a>

### LeaveWorkspaceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace} |






<a name="bytebase-v1-ListWorkspacesRequest"></a>

### ListWorkspacesRequest







<a name="bytebase-v1-ListWorkspacesResponse"></a>

### ListWorkspacesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workspaces | [Workspace](#bytebase-v1-Workspace) | repeated |  |






<a name="bytebase-v1-RotateDirectorySyncTokenRequest"></a>

### RotateDirectorySyncTokenRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The workspace whose directory sync token is rotated. Format: workspaces/{workspace} |






<a name="bytebase-v1-RotateDirectorySyncTokenResponse"></a>

### RotateDirectorySyncTokenResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The new token, in plaintext. This is the only time it is ever returned. |






<a name="bytebase-v1-UpdateWorkspaceRequest"></a>

### UpdateWorkspaceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| workspace | [Workspace](#bytebase-v1-Workspace) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |






<a name="bytebase-v1-Workspace"></a>

### Workspace



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace} |
| title | [string](#string) |  |  |
| logo | [string](#string) |  | The branding logo. |





 

 

 


<a name="bytebase-v1-WorkspaceService"></a>

### WorkspaceService
WorkspaceService manages workspace-level operations and profile.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetWorkspace | [GetWorkspaceRequest](#bytebase-v1-GetWorkspaceRequest) | [Workspace](#bytebase-v1-Workspace) | Gets a workspace by name. Supports &#34;workspaces/-&#34; to resolve the current workspace: - Authenticated: uses the workspace from JWT context - Self-hosted unauthenticated: returns the single workspace - SaaS unauthenticated: returns minimal response |
| ListWorkspaces | [ListWorkspacesRequest](#bytebase-v1-ListWorkspacesRequest) | [ListWorkspacesResponse](#bytebase-v1-ListWorkspacesResponse) | Lists all workspaces the current user is a member of. |
| UpdateWorkspace | [UpdateWorkspaceRequest](#bytebase-v1-UpdateWorkspaceRequest) | [Workspace](#bytebase-v1-Workspace) | Updates a workspace. Currently only title can be updated. |
| GetIamPolicy | [GetIamPolicyRequest](#bytebase-v1-GetIamPolicyRequest) | [IamPolicy](#bytebase-v1-IamPolicy) | Retrieves IAM policy for the workspace. Permissions required: bb.workspaces.getIamPolicy |
| DeleteWorkspace | [DeleteWorkspaceRequest](#bytebase-v1-DeleteWorkspaceRequest) | [LoginResponse](#bytebase-v1-LoginResponse) | Deletes a workspace. SaaS only. Cancels any active subscription and soft-deletes the workspace so all associated data becomes inaccessible. Requires workspace admin permission. |
| LeaveWorkspace | [LeaveWorkspaceRequest](#bytebase-v1-LeaveWorkspaceRequest) | [LoginResponse](#bytebase-v1-LoginResponse) | Removes the calling user from a workspace and switches to the next available workspace. Available to any workspace member. Fails if the caller is the last workspace admin. |
| SetIamPolicy | [SetIamPolicyRequest](#bytebase-v1-SetIamPolicyRequest) | [IamPolicy](#bytebase-v1-IamPolicy) | Sets IAM policy for the workspace. Permissions required: bb.workspaces.setIamPolicy |
| RotateDirectorySyncToken | [RotateDirectorySyncTokenRequest](#bytebase-v1-RotateDirectorySyncTokenRequest) | [RotateDirectorySyncTokenResponse](#bytebase-v1-RotateDirectorySyncTokenResponse) | Mints a new directory sync (SCIM) token, immediately invalidating the previous one. The plaintext token is returned exactly once and cannot be retrieved afterwards; only its hash is stored. Callers that lose it must rotate again and update their identity provider. Permissions required: bb.workspaces.rotateDirectorySyncToken |

 



## Scalar Value Types

| .proto Type | Notes | C++ | Java | Python | Go | C# | PHP | Ruby |
| ----------- | ----- | --- | ---- | ------ | -- | -- | --- | ---- |
| <a name="double" /> double |  | double | double | float | float64 | double | float | Float |
| <a name="float" /> float |  | float | float | float | float32 | float | float | Float |
| <a name="int32" /> int32 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint32 instead. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="int64" /> int64 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint64 instead. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="uint32" /> uint32 | Uses variable-length encoding. | uint32 | int | int/long | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="uint64" /> uint64 | Uses variable-length encoding. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum or Fixnum (as required) |
| <a name="sint32" /> sint32 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int32s. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sint64" /> sint64 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int64s. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="fixed32" /> fixed32 | Always four bytes. More efficient than uint32 if values are often greater than 2^28. | uint32 | int | int | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="fixed64" /> fixed64 | Always eight bytes. More efficient than uint64 if values are often greater than 2^56. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum |
| <a name="sfixed32" /> sfixed32 | Always four bytes. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sfixed64" /> sfixed64 | Always eight bytes. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="bool" /> bool |  | bool | boolean | boolean | bool | bool | boolean | TrueClass/FalseClass |
| <a name="string" /> string | A string must always contain UTF-8 encoded or 7-bit ASCII text. | string | String | str/unicode | string | string | string | String (UTF-8) |
| <a name="bytes" /> bytes | May contain any arbitrary sequence of bytes. | string | ByteString | str | []byte | ByteString | string | String (ASCII-8BIT) |

