-- PostgreSQL enrollment workload: serial keys, time-window filters, JSONB profile.
CREATE TABLE students (
  student_id BIGSERIAL PRIMARY KEY,
  full_name TEXT NOT NULL,
  email TEXT NOT NULL,
  profile JSONB
);

CREATE TABLE courses (
  course_id BIGSERIAL PRIMARY KEY,
  course_code TEXT NOT NULL,
  title TEXT NOT NULL,
  credits INTEGER NOT NULL
);

CREATE TABLE enrollments (
  enrollment_id BIGSERIAL PRIMARY KEY,
  student_id BIGINT NOT NULL,
  course_id BIGINT NOT NULL,
  enrolled_at TIMESTAMPTZ NOT NULL,
  status TEXT NOT NULL,
  grade NUMERIC(4,2),
  CONSTRAINT fk_enrollments_student FOREIGN KEY (student_id) REFERENCES students (student_id),
  CONSTRAINT fk_enrollments_course FOREIGN KEY (course_id) REFERENCES courses (course_id)
);

CREATE INDEX idx_students_email ON students (email) INCLUDE (full_name);
