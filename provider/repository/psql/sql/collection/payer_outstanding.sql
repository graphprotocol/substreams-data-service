SELECT
    COALESCE((
        SELECT SUM(GREATEST(value_aggregate - COALESCE(collected_value_aggregate, 0), 0))
        FROM collection_records
        WHERE payer = :payer
          AND service_provider = :service_provider
          AND data_service = :data_service
          AND state <> 'collected'
          AND collection_id <> decode(repeat('00', 32), 'hex')
    ), 0) + COALESCE((
        SELECT SUM(GREATEST(COALESCE(total_cost, 0) - COALESCE(baseline_cost, 0), 0))
        FROM sessions
        WHERE payer = :payer
          AND receiver = :service_provider
          AND data_service = :data_service
          AND status = 'active'
          AND id <> :exclude_session_id
    ), 0) AS outstanding
