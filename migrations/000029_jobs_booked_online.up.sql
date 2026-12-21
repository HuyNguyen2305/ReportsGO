-- Whether the job was booked by the customer online. The portal's views fill it from the booking's source.
ALTER TABLE jobs ADD COLUMN booked_online boolean NOT NULL DEFAULT false;
