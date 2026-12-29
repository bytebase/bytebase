CREATE TABLE ai_usage (
    workspace text NOT NULL REFERENCES workspace(resource_id),
    -- The UTC hour in which the requests started.
    hour timestamptz NOT NULL,
    -- users/{email} of the person who asked. Empty means Automatic.
    actor text NOT NULL,
    -- Project ID only, not projects/{id}. Empty means No project.
    project text NOT NULL,
    -- AGENT, SQL_EDITOR_SUGGESTION, AI_SQL_REVIEW, RELEASE_CHECK or OTHER.
    -- Enum: AIUsage.Feature (proto/store/store/ai_usage.proto)
    feature text NOT NULL,
    -- One chat, review run or release check. Empty means none.
    session text NOT NULL,
    -- Enum: AISetting.Provider (proto/store/store/setting.proto)
    provider text NOT NULL,
    model text NOT NULL,
    requests integer NOT NULL,
    failed_requests integer NOT NULL,
    -- Requests that reported their tokens.
    reported_requests integer NOT NULL,
    -- Sums of the reported counts. NULL means no request reported the count.
    input_tokens bigint,
    cached_input_tokens bigint,
    cache_write_tokens bigint,
    output_tokens bigint,
    PRIMARY KEY (workspace, hour, actor, project, feature, session, provider, model)
);
