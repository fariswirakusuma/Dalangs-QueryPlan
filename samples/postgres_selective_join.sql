SELECT e.enrollment_id, s.full_name, c.title, e.enrolled_at
FROM enrollments e
JOIN courses c ON c.course_id = e.course_id
JOIN students s ON s.student_id = e.student_id
WHERE e.course_id = 42
  AND e.enrolled_at >= '2026-09-01 00:00:00+00'
  AND e.enrolled_at < '2026-10-01 00:00:00+00';
