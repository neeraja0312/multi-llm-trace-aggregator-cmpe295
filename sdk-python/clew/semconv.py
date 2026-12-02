"""Attribute names. Contract 1 (contracts/semconv/clew-causal.md) plus the OTel GenAI ones we set.

Never type these strings anywhere else in the SDK.
"""

# OTel GenAI (Development stability; pinned to the semconv-genai commit in docs/semconv-gap-analysis.md)
GEN_AI_OPERATION_NAME = "gen_ai.operation.name"
GEN_AI_AGENT_NAME = "gen_ai.agent.name"
GEN_AI_TOOL_NAME = "gen_ai.tool.name"

OP_INVOKE_AGENT = "invoke_agent"
OP_EXECUTE_TOOL = "execute_tool"
OP_CHAT = "chat"

# clew.* v0.1
AGENT_INSTANCE_ID = "clew.agent.instance_id"
CAUSAL_CLOCK = "clew.causal.clock"
CAUSAL_ATTEMPT = "clew.causal.attempt"
CAUSAL_LOOP_ID = "clew.causal.loop.id"
CAUSAL_LOOP_ITERATION = "clew.causal.loop.iteration"
CAUSAL_EDGE_TYPE = "clew.causal.edge_type"  # on span links

EDGE_INVOKE = "invoke"
EDGE_HANDOFF = "handoff"
EDGE_DATA_DEP = "data_dep"
EDGE_RETRY = "retry"
EDGE_FAN_IN = "fan_in"
EDGE_TYPES = (EDGE_INVOKE, EDGE_HANDOFF, EDGE_DATA_DEP, EDGE_RETRY, EDGE_FAN_IN)

DECISION_EVENT = "clew.decision"
DECISION_TYPE = "clew.decision.type"
DECISION_SELECTED = "clew.decision.selected"
DECISION_CANDIDATES = "clew.decision.candidates"
DECISION_CONFIDENCE = "clew.decision.confidence"
DECISION_RATIONALE = "clew.decision.rationale"

SEMCONV_VERSION = "0.1.0"
