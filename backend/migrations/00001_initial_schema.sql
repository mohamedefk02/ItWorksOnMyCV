-- +goose Up
-- +goose StatementBegin

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE latex_templates (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    engine         TEXT NOT NULL CHECK (engine IN ('pdflatex', 'xelatex')),
    entry_file     TEXT NOT NULL DEFAULT 'main.tex',
    region_map     JSONB NOT NULL DEFAULT '{}'::jsonb,
    baseline_pages INT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_latex_templates_user_id ON latex_templates(user_id);

CREATE TABLE master_cvs (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name              TEXT NOT NULL,
    active_version_id UUID,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_master_cvs_user_id ON master_cvs(user_id);

CREATE TABLE cv_versions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    master_cv_id        UUID NOT NULL REFERENCES master_cvs(id) ON DELETE CASCADE,
    template_id         UUID REFERENCES latex_templates(id) ON DELETE SET NULL,
    version_number      INT NOT NULL,
    storage_dir         TEXT NOT NULL,
    entry_file          TEXT NOT NULL DEFAULT 'main.tex',
    detected_engine     TEXT NOT NULL DEFAULT 'pdflatex' CHECK (detected_engine IN ('pdflatex', 'xelatex')),
    parse_status        TEXT NOT NULL DEFAULT 'pending' CHECK (parse_status IN ('pending', 'parsed', 'needs_mapping', 'failed')),
    parse_confidence    REAL,
    compile_status      TEXT NOT NULL DEFAULT 'pending' CHECK (compile_status IN ('pending', 'running', 'succeeded', 'failed')),
    baseline_page_count INT,
    baseline_pdf_path   TEXT,
    compile_log_path    TEXT,
    baseline_warnings   JSONB NOT NULL DEFAULT '[]'::jsonb,
    file_manifest       JSONB NOT NULL DEFAULT '[]'::jsonb,
    region_map          JSONB NOT NULL DEFAULT '{}'::jsonb,
    notes               TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (master_cv_id, version_number)
);
CREATE INDEX idx_cv_versions_master_cv_id ON cv_versions(master_cv_id);

ALTER TABLE master_cvs
    ADD CONSTRAINT fk_master_cvs_active_version
    FOREIGN KEY (active_version_id) REFERENCES cv_versions(id) ON DELETE SET NULL;

CREATE TABLE cv_sections (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cv_version_id UUID NOT NULL REFERENCES cv_versions(id) ON DELETE CASCADE,
    section_key   TEXT NOT NULL,
    section_type  TEXT NOT NULL CHECK (section_type IN (
        'personal', 'summary', 'education', 'experience', 'project',
        'skills', 'certification', 'achievement', 'language', 'other'
    )),
    title         TEXT NOT NULL,
    source_file   TEXT NOT NULL,
    start_byte    INT,
    end_byte      INT,
    sort_order    INT NOT NULL DEFAULT 0,
    is_editable   BOOLEAN NOT NULL DEFAULT TRUE,
    macro_pattern JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (cv_version_id, section_key)
);
CREATE INDEX idx_cv_sections_version_id ON cv_sections(cv_version_id);

CREATE TABLE cv_facts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cv_version_id   UUID NOT NULL REFERENCES cv_versions(id) ON DELETE CASCADE,
    section_id      UUID NOT NULL REFERENCES cv_sections(id) ON DELETE CASCADE,
    parent_fact_id  UUID REFERENCES cv_facts(id) ON DELETE CASCADE,
    fact_type       TEXT NOT NULL CHECK (fact_type IN ('entry', 'bullet', 'skill_group', 'metadata')),
    original_text   TEXT NOT NULL,
    structured_data JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_file     TEXT NOT NULL,
    start_byte      INT,
    end_byte        INT,
    sort_order      INT NOT NULL DEFAULT 0,
    is_verified     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_cv_facts_version_id ON cv_facts(cv_version_id);
CREATE INDEX idx_cv_facts_section_id ON cv_facts(section_id);
CREATE INDEX idx_cv_facts_parent_id ON cv_facts(parent_fact_id);

CREATE TABLE applications (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    master_cv_version_id UUID REFERENCES cv_versions(id) ON DELETE SET NULL,
    company_name         TEXT NOT NULL DEFAULT '',
    job_title            TEXT NOT NULL DEFAULT '',
    status               TEXT NOT NULL DEFAULT 'draft' CHECK (status IN (
        'draft', 'ingested', 'researched', 'analyzed', 'matched',
        'tailored', 'approved', 'applied', 'archived'
    )),
    original_url         TEXT,
    output_dir           TEXT NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_applications_user_id ON applications(user_id);
CREATE INDEX idx_applications_status ON applications(status);
CREATE INDEX idx_applications_created_at ON applications(created_at DESC);

CREATE TABLE job_descriptions (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id    UUID NOT NULL UNIQUE REFERENCES applications(id) ON DELETE CASCADE,
    source_type       TEXT NOT NULL CHECK (source_type IN ('text', 'url', 'pdf', 'docx', 'image', 'manual')),
    raw_input_path    TEXT,
    raw_text          TEXT NOT NULL DEFAULT '',
    extraction_status TEXT NOT NULL DEFAULT 'succeeded' CHECK (extraction_status IN ('succeeded', 'failed', 'manual')),
    extraction_error  TEXT,
    company_name      TEXT NOT NULL DEFAULT '',
    job_title         TEXT NOT NULL DEFAULT '',
    location          TEXT NOT NULL DEFAULT '',
    employment_type   TEXT NOT NULL DEFAULT '',
    normalized_data   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE company_research (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id UUID NOT NULL UNIQUE REFERENCES applications(id) ON DELETE CASCADE,
    status         TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    report         JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message  TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE research_sources (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_research_id UUID NOT NULL REFERENCES company_research(id) ON DELETE CASCADE,
    url                 TEXT NOT NULL,
    title               TEXT NOT NULL DEFAULT '',
    snippet             TEXT NOT NULL DEFAULT '',
    publisher           TEXT NOT NULL DEFAULT '',
    retrieved_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_research_sources_research_id ON research_sources(company_research_id);

CREATE TABLE job_requirements (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id        UUID NOT NULL UNIQUE REFERENCES applications(id) ON DELETE CASCADE,
    status                TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    mandatory_reqs        JSONB NOT NULL DEFAULT '[]'::jsonb,
    preferred_reqs        JSONB NOT NULL DEFAULT '[]'::jsonb,
    technical_skills      JSONB NOT NULL DEFAULT '[]'::jsonb,
    frameworks_languages  JSONB NOT NULL DEFAULT '[]'::jsonb,
    architecture_concepts JSONB NOT NULL DEFAULT '[]'::jsonb,
    tools_infrastructure  JSONB NOT NULL DEFAULT '[]'::jsonb,
    domain_knowledge      JSONB NOT NULL DEFAULT '[]'::jsonb,
    responsibilities      JSONB NOT NULL DEFAULT '[]'::jsonb,
    ats_keywords          JSONB NOT NULL DEFAULT '[]'::jsonb,
    distinction_notes     JSONB NOT NULL DEFAULT '[]'::jsonb,
    error_message         TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE matching_reports (
    id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id         UUID NOT NULL UNIQUE REFERENCES applications(id) ON DELETE CASCADE,
    cv_version_id          UUID REFERENCES cv_versions(id) ON DELETE SET NULL,
    status                 TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    strong_matches         JSONB NOT NULL DEFAULT '[]'::jsonb,
    partial_matches        JSONB NOT NULL DEFAULT '[]'::jsonb,
    missing_skills         JSONB NOT NULL DEFAULT '[]'::jsonb,
    recommended_experiences JSONB NOT NULL DEFAULT '[]'::jsonb,
    recommended_projects   JSONB NOT NULL DEFAULT '[]'::jsonb,
    valuable_achievements  JSONB NOT NULL DEFAULT '[]'::jsonb,
    visibility_suggestions JSONB NOT NULL DEFAULT '[]'::jsonb,
    overall_summary        TEXT NOT NULL DEFAULT '',
    error_message          TEXT,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE generated_cvs (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id       UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    source_cv_version_id UUID REFERENCES cv_versions(id) ON DELETE SET NULL,
    active_version_id    UUID,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_generated_cvs_application_id ON generated_cvs(application_id);

CREATE TABLE generated_cv_versions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    generated_cv_id     UUID NOT NULL REFERENCES generated_cvs(id) ON DELETE CASCADE,
    version_number      INT NOT NULL,
    status              TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'exported')),
    tailored_content    JSONB NOT NULL DEFAULT '{}'::jsonb,
    validation_warnings JSONB NOT NULL DEFAULT '[]'::jsonb,
    diff_summary        JSONB NOT NULL DEFAULT '{}'::jsonb,
    storage_dir         TEXT NOT NULL DEFAULT '',
    tex_entry_path      TEXT,
    pdf_path            TEXT,
    compile_status      TEXT NOT NULL DEFAULT 'pending' CHECK (compile_status IN ('pending', 'running', 'succeeded', 'failed')),
    compile_log_path    TEXT,
    page_count          INT,
    baseline_page_count INT,
    layout_warnings     JSONB NOT NULL DEFAULT '[]'::jsonb,
    approved_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (generated_cv_id, version_number)
);
CREATE INDEX idx_generated_cv_versions_parent ON generated_cv_versions(generated_cv_id);

ALTER TABLE generated_cvs
    ADD CONSTRAINT fk_generated_cvs_active_version
    FOREIGN KEY (active_version_id) REFERENCES generated_cv_versions(id) ON DELETE SET NULL;

CREATE TABLE ai_usage_logs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            UUID REFERENCES users(id) ON DELETE SET NULL,
    application_id     UUID REFERENCES applications(id) ON DELETE SET NULL,
    task_type          TEXT NOT NULL,
    model              TEXT NOT NULL,
    prompt_version     TEXT NOT NULL,
    input_tokens       INT NOT NULL DEFAULT 0,
    output_tokens      INT NOT NULL DEFAULT 0,
    latency_ms         INT NOT NULL DEFAULT 0,
    estimated_cost_usd NUMERIC(12, 6) NOT NULL DEFAULT 0,
    status             TEXT NOT NULL CHECK (status IN ('succeeded', 'failed')),
    error_message      TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ai_usage_logs_app_id ON ai_usage_logs(application_id);
CREATE INDEX idx_ai_usage_logs_created_at ON ai_usage_logs(created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS ai_usage_logs;
ALTER TABLE generated_cvs DROP CONSTRAINT IF EXISTS fk_generated_cvs_active_version;
DROP TABLE IF EXISTS generated_cv_versions;
DROP TABLE IF EXISTS generated_cvs;
DROP TABLE IF EXISTS matching_reports;
DROP TABLE IF EXISTS job_requirements;
DROP TABLE IF EXISTS research_sources;
DROP TABLE IF EXISTS company_research;
DROP TABLE IF EXISTS job_descriptions;
DROP TABLE IF EXISTS applications;
DROP TABLE IF EXISTS cv_facts;
DROP TABLE IF EXISTS cv_sections;
ALTER TABLE master_cvs DROP CONSTRAINT IF EXISTS fk_master_cvs_active_version;
DROP TABLE IF EXISTS cv_versions;
DROP TABLE IF EXISTS master_cvs;
DROP TABLE IF EXISTS latex_templates;
DROP TABLE IF EXISTS users;

-- +goose StatementEnd
