-- Material Use, Device Tracking and System Email History are gone: the portal never fills them.
DROP TABLE job_materials;
DROP TABLE materials;
DROP TABLE job_device_checks;
DROP TABLE devices;
DROP TABLE system_emails;
DROP TYPE email_type;
DROP TYPE email_status;
-- Documents are gone too.
DROP TABLE documents;
DROP TABLE document_types;
DROP TYPE document_status;
