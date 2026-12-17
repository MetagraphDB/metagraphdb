# Цифровые двойники / Digital Twins

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [Запуск / Setup](../payment.md) · [MDB Query](../query.md)

Насос P7 подаёт воду в два контура. В его собственном графе находятся двигатель и уплотнение S4. На схеме установки один и тот же насос входит в контуры охлаждения и промывки. От уплотнения до каждого контура два уровня вложенности.

![Цифровые двойники / Digital Twins](../brand/twin.png)

При заявке на замену уплотнения система обслуживания поднимается по составу установки до обоих контуров. Затем по связям насоса она находит оборудование, которое получает воду в каждом контуре. Инженер использует список при планировании работ.

## English

Pump P7 contains a motor and seal S4. The same pump supplies cooling and rinse circuits. Both circuits sit two membership levels above the seal.

Maintenance software follows membership from the seal to both circuits, then checks the pump’s outgoing connections to identify downstream equipment for work planning.

## Данные / Sample data

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

Start the [demo and Workspace](../payment.md#english). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS twin SET asset = 'Plant-1';
  CREATE NODE AS loopa SET circuit = 'Cooling';
  CREATE NODE AS loopb SET circuit = 'Rinse';
  CREATE NODE AS pump SET unit_id = 'P7';
  CREATE NODE AS seal SET part_id = 'S4';
  CREATE NODE AS motor SET part_id = 'M2';
  CREATE NODE AS tank SET unit_id = 'Tank';
  CREATE NODE AS filterunit SET unit_id = 'Filter';
  CREATE EDGE FROM motor TO seal AS e SET kind = 'assembly';
  CREATE EDGE FROM pump TO tank AS flow SET kind = 'feed';
  CREATE EDGE FROM pump TO filterunit AS flow2 SET kind = 'feed';
  CREATE FRAGMENT FOR pump AS f_pump;
  ADD seal TO f_pump;
  ADD motor TO f_pump;
  ADD e TO f_pump;
  CREATE FRAGMENT FOR loopa AS f_loopa;
  ADD pump TO f_loopa;
  ADD tank TO f_loopa;
  ADD flow TO f_loopa;
  CREATE FRAGMENT FOR loopb AS f_loopb;
  ADD pump TO f_loopb;
  ADD filterunit TO f_loopb;
  ADD flow2 TO f_loopb;
  CREATE FRAGMENT FOR twin AS f_twin;
  ADD loopa TO f_twin;
  ADD loopb TO f_twin;
  RETURN pump, loopa, loopb, twin
}
```

## Какие контуры используют узел с уплотнением S4? / Which circuits depend on the assembly containing S4?

```text
FROM NODE AS s WHERE s.part_id = 'S4'
MATCH FRAGMENT f CONTAINING s TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).circuit AS circuit
ORDER BY circuit
```

| circuit |
| --- |
| Cooling |
| Rinse |

## Куда насос подаёт воду в каждом контуре? / Where does the pump send water in each circuit?

```text
FROM EDGE AS flow WHERE NODE(flow._from).unit_id = 'P7'
MATCH FRAGMENT f CONTAINING flow DIRECTLY
RETURN NODE(f._owner).circuit AS circuit, NODE(flow._to).unit_id AS destination
ORDER BY circuit
```

| circuit | destination |
| --- | --- |
| Cooling | Tank |
| Rinse | Filter |
