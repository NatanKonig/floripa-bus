with days as (
  select (position_at at time zone 'America/Sao_Paulo')::date as day,
    count(*) as positions, count(distinct vehicle_id) as vehicles
  from vehicle_position
  where position_at < (now() at time zone 'America/Sao_Paulo')::date::timestamp at time zone 'America/Sao_Paulo'
  group by 1
  having count(*) > 100000
)
select json_build_object(
  'positions', (select sum(positions) from days),
  'vehicles', (
    select count(distinct vehicle_id) from vehicle_position
    where (position_at at time zone 'America/Sao_Paulo')::date in (select day from days)
  ),
  'since', (select min(day) from days),
  'days', (select json_agg(json_build_array(day, positions, vehicles) order by day) from days)
);
