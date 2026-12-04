WITH per_course AS (
  SELECT course_id, COUNT(*) AS enrollments, AVG(grade) AS avg_grade
  FROM enrollments
  WHERE status = 'COMPLETED'
  GROUP BY course_id
)
SELECT c.course_code, c.title, p.enrollments, p.avg_grade
FROM per_course p
JOIN courses c ON c.course_id = p.course_id
WHERE p.enrollments >= 10;
