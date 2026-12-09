DROP TRIGGER IF EXISTS trg_ride_status_outbox ON rides;
DROP FUNCTION IF EXISTS enqueue_ride_status_event();
DROP TABLE IF EXISTS ride_status_outbox;
