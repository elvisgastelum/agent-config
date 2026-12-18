CREATE TABLE IF NOT EXISTS figma_tracks (
  scope TEXT PRIMARY KEY,
  track TEXT NOT NULL CHECK (track IN ('design-led', 'frontend', 'backend', 'other')),
  reason TEXT NOT NULL,
  decided_by TEXT NOT NULL CHECK (decided_by IN ('user', 'recommendation'))
);
CREATE TABLE IF NOT EXISTS figma_designs (
  id TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  file_key TEXT NOT NULL,
  node_id TEXT,
  scope_kind TEXT NOT NULL CHECK (scope_kind IN ('page', 'section', 'frame', 'node', 'board', 'spec')),
  name TEXT NOT NULL,
  version TEXT,
  checked_at TEXT NOT NULL DEFAULT (datetime('now')),
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('candidate', 'in_scope', 'out_of_scope', 'stale', 'superseded')),
  reason TEXT
);
CREATE TABLE IF NOT EXISTS figma_elements (
  id TEXT PRIMARY KEY,
  design_id TEXT NOT NULL REFERENCES figma_designs(id),
  node_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('screen', 'state', 'transition', 'copy', 'field', 'action', 'validation', 'permission', 'data', 'component', 'token')),
  screen_id TEXT REFERENCES figma_elements(id),
  label TEXT NOT NULL,
  value TEXT,
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('in_scope', 'out_of_scope', 'deferred')),
  reason TEXT,
  deferred_to TEXT REFERENCES tickets(id) ON DELETE SET NULL,
  CHECK (status = 'in_scope' OR reason IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS figma_states (
  screen_id TEXT NOT NULL REFERENCES figma_elements(id),
  state TEXT NOT NULL CHECK (state IN ('empty', 'loading', 'error', 'success')),
  source TEXT NOT NULL CHECK (source IN ('node', 'decision', 'not_applicable')),
  element_id TEXT REFERENCES figma_elements(id),
  decision_id INTEGER REFERENCES decisions(id),
  PRIMARY KEY (screen_id, state)
);
CREATE TABLE IF NOT EXISTS figma_requirements (
  id TEXT PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  statement TEXT NOT NULL,
  origin TEXT NOT NULL CHECK (origin IN ('figma', 'not_in_figma')),
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation')),
  decision_id INTEGER REFERENCES decisions(id),
  CHECK (origin = 'figma' OR decided_by IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS figma_trace (
  requirement_id TEXT NOT NULL REFERENCES figma_requirements(id) ON DELETE CASCADE,
  element_id TEXT NOT NULL REFERENCES figma_elements(id),
  PRIMARY KEY (requirement_id, element_id)
);
CREATE TABLE IF NOT EXISTS figma_gates (
  id INTEGER PRIMARY KEY,
  gate TEXT NOT NULL CHECK (gate IN ('F1', 'F2', 'F3', 'F4', 'F5', 'F6')),
  scope TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('passed', 'blocked', 'waived', 'skipped', 'degraded')),
  reason TEXT,
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation', 'check')),
  at TEXT NOT NULL DEFAULT (datetime('now')),
  CHECK (status <> 'waived' OR decided_by = 'user')
);
CREATE TABLE IF NOT EXISTS figma_gaps (
  id INTEGER PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  epic_id TEXT REFERENCES epics(id) ON DELETE CASCADE,
  element_id TEXT REFERENCES figma_elements(id),
  kind TEXT NOT NULL CHECK (kind IN ('missing', 'differs', 'extra', 'stale', 'unverifiable', 'conflict', 'change')),
  expected TEXT,
  actual TEXT,
  severity TEXT NOT NULL CHECK (severity IN ('low', 'medium', 'high')),
  action TEXT NOT NULL CHECK (action IN ('fix', 'ask', 'defer')),
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'fixed', 'accepted', 'ticketed', 'dismissed')),
  resolution TEXT
);
CREATE VIEW IF NOT EXISTS figma_coverage AS
SELECT 'unconfirmed_design' AS problem, d.id AS item, d.name AS detail
FROM figma_designs d WHERE d.status = 'candidate'
UNION ALL
SELECT 'stale_design', d.id, d.name FROM figma_designs d WHERE d.status = 'stale'
UNION ALL
SELECT 'untraced_element', e.id, e.label FROM figma_elements e
JOIN figma_designs d ON d.id = e.design_id AND d.status IN ('in_scope', 'stale')
WHERE e.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM figma_trace t WHERE t.element_id = e.id)
UNION ALL
SELECT 'untraced_requirement', r.id, r.statement FROM figma_requirements r
WHERE r.origin = 'figma'
  AND NOT EXISTS (SELECT 1 FROM figma_trace t WHERE t.requirement_id = r.id)
UNION ALL
SELECT 'missing_state', s.id || ':' || st.state, s.label
FROM figma_elements s
JOIN figma_designs d ON d.id = s.design_id AND d.status IN ('in_scope', 'stale')
CROSS JOIN (SELECT 'empty' AS state UNION ALL SELECT 'loading' UNION ALL SELECT 'error' UNION ALL SELECT 'success') st
WHERE s.kind = 'screen' AND s.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM figma_states x WHERE x.screen_id = s.id AND x.state = st.state);
