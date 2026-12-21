ALTER TABLE collection_records ADD COLUMN collected_value_aggregate NUMERIC;
UPDATE collection_records SET collected_value_aggregate = value_aggregate WHERE state = 'collected';
CREATE INDEX idx_collection_records_payer_provider_data_service ON collection_records(payer, service_provider, data_service);
CREATE INDEX idx_sessions_payer_receiver_data_service ON sessions(payer, receiver, data_service);
